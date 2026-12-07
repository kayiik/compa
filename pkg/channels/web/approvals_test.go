package web

import (
	"context"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
)

func testApprovalPrompt() bus.ApprovalPrompt {
	return bus.ApprovalPrompt{
		ID: "ab12cd", Tool: "exec", Summary: "ls -la",
		Arguments: `{"action":"run","command":"ls -la"}`,
		ExpiresAt: time.UnixMilli(1_700_000_000_000),
	}
}

func showTestApproval(t *testing.T, ch *WebChannel) <-chan bool {
	t.Helper()
	answers := make(chan bool, 4)
	if err := ch.ShowApproval(context.Background(), "web:sess-1", testApprovalPrompt(),
		func(approve bool) error {
			answers <- approve
			return nil
		}); err != nil {
		t.Fatalf("ShowApproval() = %v", err)
	}
	return answers
}

func TestApprovalFrames(t *testing.T) {
	ch := newTestWebChannel(t)
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer ch.Stop(context.Background())
	clientConn, received, cleanup := newTestWebSocket(t)
	defer cleanup()
	pc := &webConn{id: "conn-1", conn: clientConn, sessionID: "sess-1"}
	ch.addConnForTest(pc)

	answers := showTestApproval(t, ch)
	create := mustReceiveWebMessage(t, received)
	if create.Type != TypeApprovalCreate || create.SessionID != "sess-1" ||
		create.Payload[PayloadKeyApprovalID] != "ab12cd" ||
		create.Payload[PayloadKeyTool] != "exec" ||
		create.Payload[PayloadKeySummary] != "ls -la" ||
		create.Payload[PayloadKeyExpiresAt] != float64(1_700_000_000_000) {
		t.Fatalf("create frame = %+v", create)
	}

	ch.handleMessage(pc, WebMessage{Type: TypeApprovalAnswer, ID: "req-1", Payload: map[string]any{
		PayloadKeyApprovalID: "ab12cd", PayloadKeyApprove: true,
	}})
	if got := <-answers; !got {
		t.Fatalf("answer = %v, want true", got)
	}

	ch.handleMessage(pc, WebMessage{Type: TypeApprovalAnswer, ID: "req-2", Payload: map[string]any{
		PayloadKeyApprovalID: "ab12cd", PayloadKeyApprove: "yes",
	}})
	if refused := mustReceiveWebMessage(t, received); refused.Type != TypeError ||
		refused.Payload["code"] != "invalid_answer" || refused.Payload[PayloadKeyRequestID] != "req-2" {
		t.Fatalf("non-boolean approve = %+v, want invalid_answer", refused)
	}

	ch.ApprovalResolved(context.Background(), "web:sess-1", "ab12cd", bus.ApprovalAnswered)
	resolved := mustReceiveWebMessage(t, received)
	if resolved.Type != TypeApprovalResolved || resolved.Payload[PayloadKeyApprovalID] != "ab12cd" ||
		resolved.Payload[PayloadKeyOutcome] != "answered" {
		t.Fatalf("resolved frame = %+v", resolved)
	}
	ch.handleMessage(pc, WebMessage{Type: TypeApprovalAnswer, ID: "req-3", Payload: map[string]any{
		PayloadKeyApprovalID: "ab12cd", PayloadKeyApprove: false,
	}})
	if refused := mustReceiveWebMessage(t, received); refused.Payload["code"] != "approval_not_waiting" {
		t.Fatalf("an answer after the approval resolved = %+v, want approval_not_waiting", refused)
	}
	assertNoWebMessage(t, received)
}

func TestApprovalResentOnConnect(t *testing.T) {
	ch := newTestWebChannel(t)
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer ch.Stop(context.Background())
	firstConn, firstReceived, firstCleanup := newTestWebSocket(t)
	defer firstCleanup()
	ch.addConnForTest(&webConn{id: "conn-1", conn: firstConn, sessionID: "sess-1"})
	showTestApproval(t, ch)
	mustReceiveWebMessage(t, firstReceived)

	clientConn, received, cleanup := newTestWebSocket(t)
	defer cleanup()
	pc := &webConn{id: "conn-2", conn: clientConn, sessionID: "sess-1"}
	ch.addConnForTest(pc)
	ch.resendApprovals(pc)
	create := mustReceiveWebMessage(t, received)
	if create.Type != TypeApprovalCreate || create.Payload[PayloadKeyApprovalID] != "ab12cd" {
		t.Fatalf("re-sent create = %+v", create)
	}
}

func TestApprovalWithoutASocketIsQueuedForReconnect(t *testing.T) {
	ch := newTestWebChannel(t)
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer ch.Stop(context.Background())
	if err := ch.ShowApproval(context.Background(), "web:sess-1", testApprovalPrompt(),
		func(bool) error { return nil }); err != nil {
		t.Fatalf("ShowApproval() with no socket = %v", err)
	}
	if _, ok := ch.waitingApproval("web:sess-1", "ab12cd"); !ok {
		t.Fatal("queued approval is missing")
	}
	clientConn, received, cleanup := newTestWebSocket(t)
	defer cleanup()
	pc := &webConn{id: "conn-1", conn: clientConn, sessionID: "sess-1"}
	ch.addConnForTest(pc)
	ch.resendApprovals(pc)
	if create := mustReceiveWebMessage(t, received); create.Type != TypeApprovalCreate ||
		create.Payload[PayloadKeyApprovalID] != "ab12cd" {
		t.Fatalf("reconnected approval = %+v", create)
	}
}

func TestRestartNoticesReplayOnConnect(t *testing.T) {
	ch := newTestWebChannel(t)
	if err := ch.Start(context.Background()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer ch.Stop(context.Background())
	ch.SetRestartNotices(map[string][]string{"web:sess-9": {"Compa restarted, so this was cancelled: Approval: exec"}})

	clientConn, received, cleanup := newTestWebSocket(t)
	defer cleanup()
	pc := &webConn{id: "conn-1", conn: clientConn, sessionID: "sess-9"}
	ch.addConnForTest(pc)
	ch.sendRestartNotices(pc)
	notice := mustReceiveWebMessage(t, received)
	if notice.Type != TypeMessageCreate || notice.SessionID != "sess-9" ||
		notice.Payload[PayloadKeyContent] != "Compa restarted, so this was cancelled: Approval: exec" {
		t.Fatalf("notice = %+v", notice)
	}
	// Delivered once: a second open gets nothing.
	other, otherReceived, otherCleanup := newTestWebSocket(t)
	defer otherCleanup()
	otherPC := &webConn{id: "conn-2", conn: other, sessionID: "sess-9"}
	ch.addConnForTest(otherPC)
	ch.sendRestartNotices(otherPC)
	assertNoWebMessage(t, otherReceived)
}
