package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels"
)

// approvalPresenterChannel shows approvals with a card instead of the text message.
type approvalPresenterChannel struct {
	approvalChannel
	shown    chan bus.ApprovalPrompt
	respond  chan channels.ApprovalResponder
	resolved chan string
}

func (c *approvalPresenterChannel) ShowApproval(_ context.Context, chatID string, prompt bus.ApprovalPrompt, respond channels.ApprovalResponder) error {
	c.shown <- prompt
	c.respond <- respond
	return nil
}

func (c *approvalPresenterChannel) ApprovalResolved(_ context.Context, _, id, outcome string) {
	c.resolved <- outcome
}

// approvalPresenterChannels runs a web channel that shows approvals.
type approvalPresenterChannels struct {
	approvalChannels
	presenter *approvalPresenterChannel
}

func (c approvalPresenterChannels) GetChannel(name string) (channels.Channel, bool) {
	if name == "web" {
		return c.presenter, true
	}
	return c.approvalChannels.GetChannel(name)
}

func newPresenterApprovalTestLoop(t *testing.T) (*AgentLoop, *bus.MessageBus, *approvalPresenterChannel) {
	t.Helper()
	al, msgBus := newApprovalTestLoop(t)
	presenter := &approvalPresenterChannel{
		approvalChannel: approvalChannel{name: "web"},
		shown:           make(chan bus.ApprovalPrompt, 1),
		respond:         make(chan channels.ApprovalResponder, 1),
		resolved:        make(chan string, 1),
	}
	al.channelManager = approvalPresenterChannels{approvalChannels: al.channelManager.(approvalChannels), presenter: presenter}
	return al, msgBus, presenter
}

func ownerWeb(chatID string) *bus.InboundContext {
	return &bus.InboundContext{Channel: "web", ChatID: chatID, SenderID: "web:1", SenderIsOwner: true}
}

func TestApprovalPresenterCard(t *testing.T) {
	al, msgBus, presenter := newPresenterApprovalTestLoop(t)
	inbound := ownerWeb("chat-1")

	done := askOwnerInBackground(al, context.Background(), inbound, "exec", runCommand("ls -la"))
	var shown bus.ApprovalPrompt
	select {
	case shown = <-presenter.shown:
	case <-time.After(5 * time.Second):
		t.Fatal("no approval was shown")
	}
	if shown.Tool != "exec" || !strings.Contains(shown.Summary, "ls -la") {
		t.Fatalf("prompt = %+v", shown)
	}
	// The text form must not be posted as well.
	noPost(t, msgBus)
	var respond channels.ApprovalResponder
	select {
	case respond = <-presenter.respond:
	case <-time.After(5 * time.Second):
		t.Fatal("no responder was given")
	}
	if err := respond(true); err != nil {
		t.Fatalf("respond = %v", err)
	}
	if answer := waitOwnerAnswer(t, done); !answer.approved {
		t.Fatalf("answer = %+v, want approved", answer)
	}
	select {
	case outcome := <-presenter.resolved:
		if outcome != bus.ApprovalAnswered {
			t.Fatalf("resolved = %q, want answered", outcome)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the presenter was not told the approval resolved")
	}
}

func TestApprovalTextPathForOtherChannels(t *testing.T) {
	al, msgBus := newApprovalTestLoop(t)
	inbound := ownerTelegram("chat-1")

	done := askOwnerInBackground(al, context.Background(), inbound, "exec", runCommand("ls -la"))
	_, id := nextApprovalRequest(t, msgBus)
	reply(al, inbound, "/approve "+id)
	if answer := waitOwnerAnswer(t, done); !answer.approved {
		t.Fatalf("answer = %+v, want approved", answer)
	}
}
