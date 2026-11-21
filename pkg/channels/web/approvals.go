package web

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels"
	"github.com/kayiik/compa/pkg/identity"
)

// Approvals the agent asks the owner about: the web chat shows them as
// approval.create frames instead of the text message, and takes the owner's
// approval.answer. An approval waits until the agent resolves it; a socket
// that joins the session meanwhile gets its approval.create again, with the
// same approval_id.

// webApproval is an approval waiting in a session.
type webApproval struct {
	prompt  bus.ApprovalPrompt
	respond channels.ApprovalResponder
}

var _ channels.ApprovalPresenter = (*WebChannel)(nil)

// ShowApproval implements channels.ApprovalPresenter. A disconnected owner
// still has to be able to approve the turn after reconnecting, so a pending
// approval stays queued when there is no socket to receive it yet.
//
// The frames are written under approvalsMu, as resendApprovals writes its
// own, so a socket never gets an approval.create after that approval's
// approval.resolved.
func (c *WebChannel) ShowApproval(
	_ context.Context,
	chatID string,
	prompt bus.ApprovalPrompt,
	respond channels.ApprovalResponder,
) error {
	if prompt.ID == "" || respond == nil {
		return errors.New("approval without id or responder")
	}
	c.approvalsMu.Lock()
	defer c.approvalsMu.Unlock()
	if c.approvals == nil {
		c.approvals = make(map[string]map[string]webApproval)
	}
	byID := c.approvals[chatID]
	if byID == nil {
		byID = make(map[string]webApproval)
		c.approvals[chatID] = byID
	}
	byID[prompt.ID] = webApproval{prompt: prompt, respond: respond}

	if err := c.broadcastToSession(chatID, approvalCreateFrame(prompt)); err != nil && !errors.Is(err, channels.ErrSendFailed) {
		c.dropApprovalLocked(chatID, prompt.ID)
		return err
	}
	return nil
}

// ApprovalResolved implements channels.ApprovalPresenter: the session's
// sockets get approval.resolved, to drop the approval.
func (c *WebChannel) ApprovalResolved(_ context.Context, chatID, id, outcome string) {
	c.approvalsMu.Lock()
	defer c.approvalsMu.Unlock()
	c.dropApprovalLocked(chatID, id)
	_ = c.broadcastToSession(chatID, newMessage(TypeApprovalResolved, map[string]any{
		PayloadKeyApprovalID: id,
		PayloadKeyOutcome:    outcome,
	}))
}

func approvalCreateFrame(prompt bus.ApprovalPrompt) WebMessage {
	return newMessage(TypeApprovalCreate, map[string]any{
		PayloadKeyApprovalID: prompt.ID,
		PayloadKeyTool:       prompt.Tool,
		PayloadKeySummary:    prompt.Summary,
		PayloadKeyArguments:  prompt.Arguments,
		PayloadKeyExpiresAt:  prompt.ExpiresAt.UnixMilli(),
	})
}

// dropApprovalLocked forgets the approval id of chatID. Must be called with
// approvalsMu held.
func (c *WebChannel) dropApprovalLocked(chatID, id string) {
	if byID := c.approvals[chatID]; byID != nil {
		delete(byID, id)
		if len(byID) == 0 {
			delete(c.approvals, chatID)
		}
	}
}

// waitingApprovalsLocked returns the approvals waiting in chatID, oldest
// first. Must be called with approvalsMu held.
func (c *WebChannel) waitingApprovalsLocked(chatID string) []webApproval {
	waiting := make([]webApproval, 0, len(c.approvals[chatID]))
	for _, a := range c.approvals[chatID] {
		waiting = append(waiting, a)
	}
	sort.Slice(waiting, func(i, j int) bool {
		return waiting[i].prompt.ExpiresAt.Before(waiting[j].prompt.ExpiresAt)
	})
	return waiting
}

func (c *WebChannel) waitingApproval(chatID, id string) (webApproval, bool) {
	c.approvalsMu.Lock()
	defer c.approvalsMu.Unlock()
	a, ok := c.approvals[chatID][id]
	return a, ok
}

// resendApprovals sends a socket that joined a session the approvals waiting
// there. It holds approvalsMu while it writes, as ShowApproval and
// ApprovalResolved do, so an approval resolved meanwhile is resent before its
// approval.resolved, or not at all.
func (c *WebChannel) resendApprovals(pc *webConn) {
	c.approvalsMu.Lock()
	defer c.approvalsMu.Unlock()
	for _, a := range c.waitingApprovalsLocked("web:" + pc.sessionID) {
		frame := approvalCreateFrame(a.prompt)
		frame.SessionID = pc.sessionID
		_ = pc.writeJSON(frame)
	}
}

// handleApprovalAnswer takes an approval.answer. Only the owner's counts, as
// only the owner's messages do.
func (c *WebChannel) handleApprovalAnswer(pc *webConn, msg WebMessage) {
	refuse := func(code, message string) {
		_ = pc.writeJSON(newErrorWithPayload(code, message, map[string]any{PayloadKeyRequestID: msg.ID}))
	}
	sender := bus.SenderInfo{
		Platform:    "web",
		PlatformID:  "web-user",
		CanonicalID: identity.BuildCanonicalID("web", "web-user"),
	}
	allowed := c.IsAllowedSender
	if c.allowSenderFn != nil {
		allowed = c.allowSenderFn
	}
	if !allowed(sender) {
		refuse("forbidden", "only the owner can answer approvals")
		return
	}
	sessionID := msg.SessionID
	if sessionID == "" {
		sessionID = pc.sessionID
	}
	id, _ := msg.Payload[PayloadKeyApprovalID].(string)
	a, ok := c.waitingApproval("web:"+sessionID, strings.TrimSpace(id))
	if !ok {
		refuse("approval_not_waiting", "no such approval is waiting for an answer")
		return
	}
	approve, err := parseApprovalAnswer(msg.Payload[PayloadKeyApprove])
	if err != nil {
		refuse("invalid_answer", err.Error())
		return
	}
	if err := a.respond(approve); err != nil {
		if errors.Is(err, channels.ErrApprovalNotWaiting) {
			refuse("approval_not_waiting", err.Error())
			return
		}
		refuse("invalid_answer", err.Error())
	}
}

// parseApprovalAnswer reads approval.answer's approve flag.
func parseApprovalAnswer(raw any) (bool, error) {
	approve, ok := raw.(bool)
	if !ok {
		return false, fmt.Errorf("approve must be true or false")
	}
	return approve, nil
}

// SetRestartNotices queues texts for chats whose prompts died with the
// previous run. They are sent as chat messages when the session next
// connects, or at once when it already has a socket.
func (c *WebChannel) SetRestartNotices(notices map[string][]string) {
	c.restartNoticesMu.Lock()
	if c.restartNotices == nil {
		c.restartNotices = make(map[string][]string)
	}
	for chatID, texts := range notices {
		c.restartNotices[chatID] = append(c.restartNotices[chatID], texts...)
	}
	pending := make(map[string][]string, len(c.restartNotices))
	for chatID, texts := range c.restartNotices {
		pending[chatID] = texts
	}
	c.restartNoticesMu.Unlock()
	for chatID, texts := range pending {
		for _, text := range texts {
			if err := c.broadcastToSession(chatID, newMessage(TypeMessageCreate, map[string]any{
				PayloadKeyContent: text,
			})); err != nil {
				return
			}
			c.restartNoticesMu.Lock()
			c.restartNotices[chatID] = c.restartNotices[chatID][1:]
			if len(c.restartNotices[chatID]) == 0 {
				delete(c.restartNotices, chatID)
			}
			c.restartNoticesMu.Unlock()
		}
	}
}

// sendRestartNotices delivers the restart notices queued for the session of
// pc, if any.
func (c *WebChannel) sendRestartNotices(pc *webConn) {
	c.restartNoticesMu.Lock()
	texts := c.restartNotices["web:"+pc.sessionID]
	delete(c.restartNotices, "web:"+pc.sessionID)
	c.restartNoticesMu.Unlock()
	for _, text := range texts {
		frame := newMessage(TypeMessageCreate, map[string]any{PayloadKeyContent: text})
		frame.SessionID = pc.sessionID
		_ = pc.writeJSON(frame)
	}
}
