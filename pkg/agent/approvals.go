// Compa - Ultra-lightweight personal AI agent

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels"
	"github.com/kayiik/compa/pkg/commands"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/constants"
	"github.com/kayiik/compa/pkg/cron"
	"github.com/kayiik/compa/pkg/logger"
)

// In-chat approvals: a call the approval policy says to ask about, when no
// approver is registered, waits until the owner answers "/approve <id>" or
// "/deny <id>" in chat. The request is posted in the turn's chat when the
// owner wrote the message the turn answers, and otherwise in the owner's chat.

const (
	// ownerApprovalTimeout is how long a request waits; no answer denies it.
	ownerApprovalTimeout = 10 * time.Minute
	// approvalIDLength is the length of the id /approve and /deny name.
	approvalIDLength = 6
	// approvalIDAlphabet leaves out characters easily misread for others.
	approvalIDAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	// approvalQuoteMaxRunes bounds the command or arguments a request quotes.
	// The owner approves the whole call, so a request shows it in full, and a
	// call longer than this is refused rather than asked about: a chat is no
	// place to review it.
	approvalQuoteMaxRunes = 3000

	approvalDeniedReason    = "The owner denied this call."
	approvalExpiredReason   = "No approval within 10 minutes."
	approvalNoChatReason    = "The owner's approval is needed, and there is no chat to ask the owner in."
	approvalWithdrawnReason = "The turn ended before the owner answered."
	// approvalTooLongFormat refuses a call too long to show the owner in full.
	approvalTooLongFormat = "The call is too long (%d characters) to show the owner in full for approval; " +
		"split it into shorter steps."
)

var errNoApprovalChat = errors.New("no chat to ask the owner in")

type approvalOutcome int

const (
	approvalGranted approvalOutcome = iota
	approvalRefused
	approvalExpired
	// approvalUnavailable: the owner could not be asked, or the turn ended
	// first.
	approvalUnavailable
)

// ownerApprovals holds the requests waiting for the owner's answer, in the
// owner's prompts (operatorPrompts).
type ownerApprovals struct {
	prompts *operatorPrompts
	timeout time.Duration
}

func newOwnerApprovals(prompts *operatorPrompts) *ownerApprovals {
	return &ownerApprovals{prompts: prompts, timeout: ownerApprovalTimeout}
}

// ask registers a request under a new id, posts it through post and waits
// for the owner's answer, the timeout, or the end of ctx.
func (a *ownerApprovals) ask(ctx context.Context, post func(id string) error) (approvalOutcome, error) {
	answer, outcome, err := a.prompts.wait(ctx, &operatorPrompt{kind: promptApproval}, a.timeout, post)
	switch outcome {
	case promptAnswered:
		if answer.approve {
			return approvalGranted, nil
		}
		return approvalRefused, nil
	case promptExpired:
		return approvalExpired, nil
	default:
		return approvalUnavailable, err
	}
}

// answer delivers the owner's answer to request id. It reports false when no
// request of that id is waiting: unknown, already answered or expired.
func (a *ownerApprovals) answer(id string, approve bool) bool {
	return a.prompts.deliver(id, promptApproval, promptAnswer{approve: approve})
}

// askOwnerApproval asks the owner to approve a call of toolName with args,
// for the scheduled job named job if any, and waits for the answer. reason
// tells the model why a call that was not approved may not run.
func (al *AgentLoop) askOwnerApproval(
	ctx context.Context,
	inbound *bus.InboundContext,
	toolName string,
	args map[string]any,
	job string,
) (approved bool, reason string) {
	if n := utf8.RuneCountInString(approvalQuote(toolName, args)); n > approvalQuoteMaxRunes {
		return false, fmt.Sprintf(approvalTooLongFormat, n)
	}
	if al.approvals == nil {
		return false, approvalNoChatReason
	}
	target, ok := al.approvalTarget(ctx, inbound)
	if !ok {
		return false, approvalNoChatReason
	}
	presenter := al.approvalPresenter(target.channel)
	if presenter == nil {
		outcome, err := al.askOwner(ctx, inbound, func(id string) string {
			return ownerApprovalText(toolName, args, job, id)
		}, "Approval: "+toolName)
		return mapApprovalOutcome(outcome, err)
	}
	resume := cron.PauseJobTimeout(ctx)
	defer resume()
	summary, arguments := approvalCardContent(toolName, args)
	var postedID string
	home := config.GetHome()
	outcome, err := al.approvals.ask(ctx, func(id string) error {
		prompt := bus.ApprovalPrompt{
			ID: id, Tool: toolName, Summary: summary, Arguments: arguments,
			ExpiresAt: time.Now().Add(al.approvals.timeout),
		}
		if err := presenter.ShowApproval(ctx, target.chatID, prompt, func(approve bool) error {
			if !al.approvals.answer(id, approve) {
				return channels.ErrApprovalNotWaiting
			}
			return nil
		}); err != nil {
			return err
		}
		postedID = id
		journalAdd(home, promptJournalEntry{ID: id, Kind: "approval", Channel: target.channel, ChatID: target.chatID, TopicID: target.topicID(), Summary: "Approval: " + toolName})
		// The card replaces the text request in the chat, but the enabled
		// webhooks still get their copy: a message with no channel goes to
		// the webhooks only.
		notifyCtx, notifyCancel := context.WithTimeout(ctx, 5*time.Second)
		_ = al.bus.PublishOutbound(notifyCtx, bus.OutboundMessage{
			Content: ownerApprovalText(toolName, args, job, id), Notify: true,
		})
		notifyCancel()
		return nil
	})
	approved, reason = mapApprovalOutcome(outcome, err)
	resolved := bus.ApprovalEnded
	switch {
	case approved:
		resolved = bus.ApprovalAnswered
	case outcome == approvalRefused:
		resolved = bus.ApprovalDenied
	case outcome == approvalExpired:
		resolved = bus.ApprovalExpired
	}
	if postedID != "" {
		journalRemove(home, postedID)
		resolveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		presenter.ApprovalResolved(resolveCtx, target.chatID, postedID, resolved)
		cancel()
	}
	return approved, reason
}

// mapApprovalOutcome maps the wait outcome to the model's approved flag and
// reason, as askOwner did.
func mapApprovalOutcome(outcome approvalOutcome, err error) (bool, string) {
	switch outcome {
	case approvalGranted:
		return true, ""
	case approvalRefused:
		return false, approvalDeniedReason
	case approvalExpired:
		return false, approvalExpiredReason
	}
	if errors.Is(err, errNoApprovalChat) {
		return false, approvalNoChatReason
	}
	logger.WarnCF("agent", "Approval request could not be completed", map[string]any{"error": fmt.Sprint(err)})
	return false, approvalWithdrawnReason
}

// approvalCardContent is what the approval card shows: a one-line summary and
// the call's arguments as JSON. The card shows the whole call the text form
// would show: both stop at approvalQuoteMaxRunes, and longer calls are
// refused before asking, so no approved call hides its tail.
func approvalCardContent(toolName string, args map[string]any) (summary, arguments string) {
	quote := approvalQuote(toolName, args)
	summary = quote
	if n := utf8.RuneCountInString(summary); n > 280 {
		summary = string([]rune(summary)[:277]) + "..."
	}
	arguments = compactJSON(args)
	if n := utf8.RuneCountInString(arguments); n > approvalQuoteMaxRunes {
		arguments = string([]rune(arguments)[:approvalQuoteMaxRunes-3]) + "..."
	}
	return summary, arguments
}

// approvalPresenter returns channel when it shows approvals with Approve and
// Deny.
func (al *AgentLoop) approvalPresenter(channel string) channels.ApprovalPresenter {
	cm := al.currentChannelManager()
	if cm == nil {
		return nil
	}
	ch, ok := cm.GetChannel(channel)
	if !ok {
		return nil
	}
	presenter, _ := ch.(channels.ApprovalPresenter)
	return presenter
}

// approvalQuote is what a request shows of a call: the command of a plain
// exec run, or else all the arguments.
func approvalQuote(toolName string, args map[string]any) string {
	if command, ok := execRunCommand(toolName, args); ok {
		return command
	}
	return compactJSON(args)
}

// execRunCommand returns the command of an exec run that the command alone
// describes: its other arguments, if any, only shape how it runs (timeout,
// background, pty). Any other exec call -- another action, which acts with
// data or keys rather than the command, or a run in another folder -- is
// shown with all of its arguments, so what is approved is what is shown.
func execRunCommand(toolName string, args map[string]any) (string, bool) {
	if action, _ := args["action"].(string); toolName != "exec" || action != "run" {
		return "", false
	}
	command, ok := args["command"].(string)
	if !ok {
		return "", false
	}
	for name := range args {
		switch name {
		case "action", "command", "timeout", "background", "pty":
		default:
			return "", false
		}
	}
	return command, true
}

// ownerApprovalText is the request the owner answers: the whole command to
// run, or the tool and all of its arguments, and the scheduled job it runs
// for. One line without backticks is quoted inline; anything else goes in a
// code block that nothing in it can close, so the call reads as it is.
func ownerApprovalText(toolName string, args map[string]any, job, id string) string {
	var forJob string
	if job != "" {
		forJob = fmt.Sprintf(" (scheduled job %q)", job)
	}
	reply := fmt.Sprintf("Reply /approve %s or /deny %s", id, id)
	quote := approvalQuote(toolName, args)
	inline := !strings.ContainsAny(quote, "`\r\n")
	if _, ok := execRunCommand(toolName, args); ok {
		if inline {
			return fmt.Sprintf("Approve running: `%s`%s? %s", quote, forJob, reply)
		}
		return fmt.Sprintf("Approve running this command%s? %s\n%s", forJob, reply, codeBlock(quote))
	}
	if inline {
		return fmt.Sprintf("Approve calling %s with `%s`%s? %s", toolName, quote, forJob, reply)
	}
	return fmt.Sprintf("Approve calling %s with these arguments%s? %s\n%s", toolName, forJob, reply, codeBlock(quote))
}

// codeBlock fences text with more backticks than any run of them in it, so
// nothing in text ends the block early.
func codeBlock(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + "\n" + text + "\n" + fence
}

// compactJSON renders args on one line, as written.
func compactJSON(args map[string]any) string {
	if args == nil {
		args = map[string]any{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(args); err != nil {
		return fmt.Sprint(args)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// turnSenderIsOwner reports whether the owner wrote the message a turn
// answers. A scheduled turn answers nobody's message.
func turnSenderIsOwner(ctx context.Context, inbound *bus.InboundContext) bool {
	return !isScheduledTurn(ctx) && inboundFromOwner(inbound)
}

// askOwner posts the request text gives for a new id where the owner can
// answer it, and waits for the answer. A scheduled job's run doesn't count
// the wait against its timeout.
func (al *AgentLoop) askOwner(
	ctx context.Context,
	inbound *bus.InboundContext,
	text func(id string) string,
	summary string,
) (approvalOutcome, error) {
	if al.approvals == nil {
		return approvalUnavailable, errNoApprovalChat
	}
	target, ok := al.approvalTarget(ctx, inbound)
	if !ok {
		return approvalUnavailable, errNoApprovalChat
	}
	resume := cron.PauseJobTimeout(ctx)
	defer resume()
	var postedID string
	home := config.GetHome()
	outcome, waitErr := al.approvals.ask(ctx, func(id string) error {
		if err := al.postApprovalRequest(ctx, target, text(id)); err != nil {
			return err
		}
		postedID = id
		journalAdd(home, promptJournalEntry{ID: id, Kind: "approval", Channel: target.channel, ChatID: target.chatID, TopicID: target.topicID(), Summary: summary})
		return nil
	})
	if postedID != "" {
		journalRemove(home, postedID)
	}
	return outcome, waitErr
}

// approvalChat is the chat a request is posted in.
type approvalChat struct {
	channel, chatID string
	// inbound is the turn's message when the request goes to its chat, to
	// keep its account and topic.
	inbound *bus.InboundContext
}

// approvalTarget returns the chat to ask the owner in: the turn's own when
// the owner wrote its message, otherwise the owner's chat. ok is false when
// that chat can't receive the request.
func (al *AgentLoop) approvalTarget(ctx context.Context, inbound *bus.InboundContext) (approvalChat, bool) {
	var target approvalChat
	if inboundFromAutomation(inbound) {
		// A trigger is an owner-originated message, but its synthetic session
		// cannot answer an approval. Keep the configured policy and ask the
		// actual owner chat exactly as a background/scheduled turn would.
		if al.state != nil {
			target.channel, target.chatID = al.state.GetOwnerChat()
		}
	} else if turnSenderIsOwner(ctx, inbound) {
		target = approvalChat{channel: inbound.Channel, chatID: inbound.ChatID, inbound: inbound}
	} else if al.state != nil {
		target.channel, target.chatID = al.state.GetOwnerChat()
	}
	return target, al.canPostTo(target.channel, target.chatID)
}

// canPostTo reports whether a message to channel's chatID reaches someone:
// the channel is running, and isn't one that receives nothing. The terminal
// receives the requests only when it shows them (SetTerminalChat).
func (al *AgentLoop) canPostTo(channel, chatID string) bool {
	channel = strings.TrimSpace(channel)
	if channel == "" || strings.TrimSpace(chatID) == "" || al.bus == nil {
		return false
	}
	if channel == terminalChannel {
		return al.terminalChat.Load()
	}
	if constants.IsInternalChannel(channel) {
		return false
	}
	cm := al.currentChannelManager()
	if cm == nil {
		return false
	}
	_, ok := cm.GetChannel(channel)
	return ok
}

// SetTerminalChat says whether the terminal shows what the loop posts in its
// chat, as interactive `compa-kernel agent` does. Then the owner's approval of
// a terminal turn's call is asked there; otherwise the call is denied, as
// nobody would see the request.
func (al *AgentLoop) SetTerminalChat(enabled bool) {
	al.terminalChat.Store(enabled)
}

func (al *AgentLoop) postApprovalRequest(ctx context.Context, target approvalChat, text string) error {
	outCtx := bus.NewOutboundContext(target.channel, target.chatID, "")
	if target.inbound != nil {
		outCtx = outboundContextFromInbound(target.inbound, target.channel, target.chatID, target.inbound.MessageID)
	}
	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return al.bus.PublishOutbound(pubCtx, bus.OutboundMessage{Context: outCtx, Content: text, Notify: true})
}

// parseApprovalReply parses "/approve <id>" and "/deny <id>"; ok is false
// for any other message.
func parseApprovalReply(content string) (id string, approve, ok bool) {
	name, isCommand := commands.CommandName(content)
	if !isCommand || (name != "approve" && name != "deny") {
		return "", false, false
	}
	if fields := strings.Fields(content); len(fields) > 1 {
		id = strings.ToLower(fields[1])
	}
	return id, name == "approve", true
}

// approvalReply answers a waiting request with msg's /approve or /deny and
// returns the reply for msg's chat; handled is false for any other message.
// Only the owner's answer counts, whatever commands.owner_only says.
func (al *AgentLoop) approvalReply(ctx context.Context, msg bus.InboundMessage) (reply string, handled bool) {
	if inboundFromAutomation(&msg.Context) {
		return "", false
	}
	id, approve, ok := parseApprovalReply(msg.Content)
	if !ok {
		return "", false
	}
	if fromVoiceCall(msg.Context) {
		if msg.Context.Raw[bus.MetadataKeyCallQuestionID] != "" {
			return "", false
		}
		return "Please approve or deny on screen; spoken approvals do not count.", true
	}
	if isScheduledTurn(ctx) || !senderIsOwner(msg) {
		logger.InfoCF("agent", "Approval answer refused: sender is not the owner",
			map[string]any{"channel": msg.Channel})
		return "Only the owner can approve or deny requests.", true
	}
	al.recordOwnerChat(ctx, &msg.Context)
	if id == "" {
		return "Usage: /approve <id> or /deny <id>", true
	}
	if al.approvals == nil || !al.approvals.answer(id, approve) {
		return fmt.Sprintf("No request %s is waiting for an answer; it may have expired.", id), true
	}
	if approve {
		return "Approved.", true
	}
	return "Denied.", true
}

// handleApprovalReply acts on an /approve or /deny as soon as it arrives,
// reporting whether msg was one: the turn waiting for the answer may hold
// msg's session, or every worker.
func (al *AgentLoop) handleApprovalReply(ctx context.Context, msg bus.InboundMessage, sessionKey string) bool {
	msg = bus.NormalizeInboundMessage(msg)
	reply, handled := al.approvalReply(ctx, msg)
	if !handled {
		return false
	}
	go al.publishDirectReply(ctx, msg, sessionKey, reply)
	return true
}
