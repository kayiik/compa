package voicecall

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/fake"
	"github.com/kayiik/compa/pkg/session"
)

type bridgeHarness struct {
	call         *Call
	talker       *fake.Session
	inputs       []bus.InboundMessage
	updates      []Task
	now          time.Time
	publishError error
}

func newBridgeHarness(t *testing.T, configure ...func(*Options)) *bridgeHarness {
	t.Helper()
	t.Setenv(config.EnvHome, t.TempDir())
	h := &bridgeHarness{now: time.Unix(100, 0)}
	talker := fake.New()
	if _, err := talker.Start(context.Background(), realtime.Config{Model: "fake"}); err != nil {
		t.Fatal(err)
	}
	h.talker = talker.Sessions()[0]
	t.Cleanup(func() { _, _ = h.talker.Close(context.Background()) })
	options := Options{ID: "call-1", SessionKey: session.BuildOpaqueSessionKey("voice-test"),
		Owner: bus.InboundContext{Channel: "web", ChatID: "web:s1", ChatType: "direct", SenderID: "owner", SenderIsOwner: true,
			Raw: map[string]string{bus.MetadataKeyModelSelection: "agent/model", bus.MetadataKeyVoiceID: "old-recording", bus.MetadataKeyCallControl: "stop"}},
		Talker: h.talker, Now: func() time.Time { return h.now },
		Publish: func(_ context.Context, msg bus.InboundMessage) error {
			if h.publishError != nil {
				return h.publishError
			}
			h.inputs = append(h.inputs, msg)
			return nil
		}, OnTask: func(task Task) error { h.updates = append(h.updates, task); return nil },
	}
	for _, apply := range configure {
		apply(&options)
	}
	call, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	h.call = call
	return h
}

func (h *bridgeHarness) delegate(t *testing.T, id, text string) {
	t.Helper()
	if err := h.call.Delegate(context.Background(), realtime.Delegation{ID: id, Text: text, OffsetMs: 1000}); err != nil {
		t.Fatal(err)
	}
}

func (h *bridgeHarness) observe(t *testing.T, event ReasonerEvent) {
	t.Helper()
	if event.SessionKey == "" {
		event.SessionKey = h.call.SessionKey()
	}
	if event.TurnID == "" {
		event.TurnID = "turn-1"
	}
	if err := h.call.Observe(context.Background(), event); err != nil {
		t.Fatal(err)
	}
}

func (h *bridgeHarness) start(t *testing.T) {
	h.delegate(t, "d1", "check Friday")
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnStart, MessageIDs: []string{h.inputs[0].MessageID}})
}

func TestDelegationUsesOwnerSessionAndDeduplicatesRetries(t *testing.T) {
	h := newBridgeHarness(t)
	h.delegate(t, "d1", "check Friday")
	h.delegate(t, "d1", "do not execute a retried delegation")
	if len(h.inputs) != 1 || len(h.call.Tasks()) != 1 {
		t.Fatal("delegation retry created work")
	}
	msg := h.inputs[0]
	if msg.Content != "check Friday" || msg.Context.ChatID != "web:s1" || !msg.Context.SenderIsOwner || msg.SessionKey != h.call.SessionKey() || msg.MessageID == "" {
		t.Fatalf("wrong inbound owner/session: %+v", msg)
	}
	if msg.Context.Raw[bus.MetadataKeyCallID] != "call-1" || msg.Context.Raw[bus.MetadataKeyDelegationID] != "d1" || msg.Context.Raw[bus.MetadataKeyCallRevision] != "1" || msg.Context.Raw[bus.MetadataKeyModelSelection] != "agent/model" {
		t.Fatalf("wrong call metadata: %+v", msg.Context.Raw)
	}
	if msg.Context.Raw[bus.MetadataKeyVoiceID] != "" || msg.Context.Raw[bus.MetadataKeyCallControl] != "" {
		t.Fatal("inherited old recording/control authority")
	}
}

func TestCorrectionsDropOldResultsAndContinueOnTheNewTurn(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.delegate(t, "d2", "Thursday, not Friday")
	if task := h.call.Tasks()[0]; task.ID != "d1" || task.Revision != 2 || task.Status != TaskSteered {
		t.Fatalf("correction = %+v", task)
	}
	before := len(h.talker.Commands())
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "completed", Content: "outdated Friday result"})
	if len(h.talker.Commands()) != before || h.call.Tasks()[0].Status != TaskSteered {
		t.Fatal("old revision announced or completed the new request")
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnStart, TurnID: "turn-2", MessageIDs: []string{h.inputs[1].MessageID}})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, TurnID: "turn-2", MessageIDs: []string{h.inputs[1].MessageID}, Status: "completed", Content: "Thursday is ready."})
	commands := h.talker.Commands()
	last := commands[len(commands)-1]
	if last.Kind != "commentary" || last.DelegationID != "d2" || !strings.Contains(last.Text, "Thursday is ready") || h.call.Tasks()[0].Status != TaskDone {
		t.Fatalf("latest result = %+v", last)
	}
}

func TestAppliedSteeringAndEventOwnership(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.delegate(t, "d2", "new request")
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentSteeringInjected, MessageIDs: []string{h.inputs[1].MessageID}})
	before := len(h.talker.Commands())
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "completed", Content: "old"})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentToolExecStart, SessionKey: "other-session", Tool: "wrong"})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, TurnID: "unrelated", MessageIDs: []string{h.inputs[1].MessageID}, Status: "completed", Content: "wrong"})
	if len(h.talker.Commands()) != before || h.call.Tasks()[0].Status != TaskSteered {
		t.Fatal("stale/unrelated event affected task")
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID, h.inputs[1].MessageID}, Status: "completed", Content: "current"})
	if h.call.Tasks()[0].Status != TaskDone {
		t.Fatal("applied correction did not complete")
	}
}

func TestToolNotesAreCoalescedWithoutClaimingSuccess(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentToolExecStart, Tool: "first"})
	before := len(h.talker.Commands())
	h.now = h.now.Add(time.Second)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentToolExecStart, Tool: "second"})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentToolExecStart, Tool: "latest"})
	if len(h.talker.Commands()) != before {
		t.Fatal("tool notes exceeded rate limit")
	}
	h.now = h.now.Add(4 * time.Second)
	if err := h.call.FlushProgress(context.Background()); err != nil {
		t.Fatal(err)
	}
	commands := h.talker.Commands()
	if last := commands[len(commands)-1]; last.Kind != "note" || !strings.Contains(last.Text, "Using latest") {
		t.Fatalf("coalesced note: %+v", last)
	}
	if h.call.Tasks()[0].Status != TaskRunning {
		t.Fatal("tool start claimed task success")
	}
}

func TestTransientErrorWaitsForTerminalOutcome(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentError, Error: "retrying"})
	if h.call.Tasks()[0].Status != TaskRunning {
		t.Fatal("an intermediate error became terminal")
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "error", Error: "Connection lost. Additional diagnostic."})
	commands := h.talker.Commands()
	if last := commands[len(commands)-1]; last.Kind != "commentary" || last.Text != "Result: That did not work: Connection lost." {
		t.Fatalf("failure not one sentence: %+v", last)
	}
	if h.call.Tasks()[0].Status != TaskFailed {
		t.Fatal("terminal failure not recorded")
	}
}

func TestBridgeRedactsBeforeWordOrSentenceCuts(t *testing.T) {
	h := newBridgeHarness(t)
	secret := "canary.secret phrase tail"
	unregister := config.RegisterSensitiveValuesSource(func() []string { return []string{secret} })
	defer unregister()
	h.delegate(t, "d1", strings.Repeat("word ", 13)+secret)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnStart, MessageIDs: []string{h.inputs[0].MessageID}})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "error", Error: "Bad credential " + secret + ". Details follow."})
	for _, command := range h.talker.Commands() {
		if strings.Contains(command.Text, "canary") || strings.Contains(command.Text, "phrase") {
			t.Fatalf("cut leaked a partial secret: %+v", command)
		}
	}
}

func TestApprovalNeedsTheScreenAndVoiceOnlySteers(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindApprovalRequested, PromptID: "approval-1", Tool: "write_file"})
	h.delegate(t, "spoken-approve", "/approve approval-1")
	if len(h.inputs) != 1 || h.call.Tasks()[0].Status != TaskWaitingApproval {
		t.Fatal("spoken approval executed or resolved a prompt")
	}
	h.delegate(t, "d2", "use the other file instead")
	if len(h.inputs) != 2 || h.inputs[1].Context.Raw[bus.MetadataKeyCallControl] != "" {
		t.Fatal("voice correction got control authority")
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindApprovalResolved, PromptID: "approval-1", Outcome: "approved"})
	if h.call.Tasks()[0].Status != TaskRunning {
		t.Fatal("screen approval did not resume task")
	}
	commands := h.talker.Commands()
	if !strings.Contains(commands[len(commands)-1].Text, "approved") {
		t.Fatal("approval outcome was not noted")
	}
}

func TestQuestionAnswersKeepTheirPromptIDUntilResolution(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindQuestionRequested, PromptID: "question-runtime-1", Questions: []bus.Question{{Question: "Which color?", Options: []bus.QuestionOption{{Label: "Red"}, {Label: "Blue"}}}}})
	h.delegate(t, "answer-1", "Blue")
	h.delegate(t, "answer-2", "Blue, please") // a first publication might still fail validation
	if len(h.inputs) != 3 {
		t.Fatal("question answers missing")
	}
	for _, msg := range h.inputs[1:] {
		if msg.Context.Raw[bus.MetadataKeyCallQuestionID] != "question-runtime-1" {
			t.Fatal("answer lost its prompt correlation")
		}
	}
	if task := h.call.Tasks()[0]; task.Revision != 1 || task.Status != TaskWaitingAnswer {
		t.Fatalf("answer accidentally revised work: %+v", task)
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindQuestionResolved, PromptID: "question-runtime-1", Outcome: bus.QuestionAnswered})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "completed", Content: "Blue is selected."})
	commands := h.talker.Commands()
	if last := commands[len(commands)-1]; last.DelegationID != "answer-2" || !strings.Contains(last.Text, "Blue is selected") {
		t.Fatalf("question result: %+v", last)
	}
}

func TestQuestionCommentaryPreservesAllNumberedOptionsAcrossAppends(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	questions := []bus.Question{{Question: strings.Repeat("A detailed question. ", 30), Options: []bus.QuestionOption{
		{Label: "First complete option"}, {Label: "Second complete option"}, {Label: "Last complete option"},
	}}}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindQuestionRequested, PromptID: "long-question", Questions: questions})
	var all []string
	for _, command := range h.talker.Commands() {
		if command.Kind != "commentary" {
			continue
		}
		if len(command.Text) > 450 || !strings.HasPrefix(command.Text, "Question: ") || strings.Contains(command.Text, moreOnScreen) {
			t.Fatalf("truncated/malformed question append: %+v", command)
		}
		all = append(all, command.Text)
	}
	combined := strings.Join(all, "\n")
	for _, option := range []string{"1. First complete option", "2. Second complete option", "3. Last complete option"} {
		if !strings.Contains(combined, option) {
			t.Fatalf("option disappeared from question speech: %q", option)
		}
	}
	if len(all) < 2 {
		t.Fatal("long question did not split across bounded appends")
	}
}

func TestStopIsConfirmedOnlyByAnAbortedEnd(t *testing.T) {
	for _, status := range []string{"aborted", "completed", "error"} {
		t.Run(status, func(t *testing.T) {
			h := newBridgeHarness(t)
			h.start(t)
			before := len(h.talker.Commands())
			if err := h.call.StopTask(context.Background(), "d1"); err != nil {
				t.Fatal(err)
			}
			if err := h.call.StopTask(context.Background(), "d1"); err != nil {
				t.Fatal(err)
			}
			if len(h.inputs) != 2 || h.inputs[1].Content != "/stop" || h.inputs[1].Context.Raw[bus.MetadataKeyCallControl] != bus.CallControlStop {
				t.Fatal("Stop was not published once as a screen control")
			}
			if len(h.talker.Commands()) != before {
				t.Fatal("Stop claimed confirmation before task ended")
			}
			h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: status, Content: "Already finished."})
			commands := h.talker.Commands()
			stopped := commands[len(commands)-1].Text == "Result: Stopped."
			if stopped != (status == "aborted") {
				t.Fatalf("false Stop confirmation for %s: %+v", status, commands)
			}
		})
	}
}

func TestStopAlsoConfirmsAnUnappliedCorrectionWasCanceled(t *testing.T) {
	h := newBridgeHarness(t)
	h.start(t)
	h.delegate(t, "d2", "correction still queued")
	if err := h.call.StopTask(context.Background(), "d1"); err != nil {
		t.Fatal(err)
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "aborted"})
	if h.call.Tasks()[0].Status != TaskStopped {
		t.Fatal("unapplied correction hid a real Stop confirmation")
	}
}

func TestStopOfQueuedInputWaitsForItsAcknowledgedCancellation(t *testing.T) {
	h := newBridgeHarness(t)
	h.delegate(t, "d1", "not yet in a model turn")
	if err := h.call.StopTask(context.Background(), "d1"); err != nil {
		t.Fatal(err)
	}
	if h.call.Tasks()[0].Status == TaskStopped || len(h.talker.Commands()) != 0 {
		t.Fatal("queued Stop falsely confirmed")
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, TurnID: "pending-input-1", MessageIDs: []string{h.inputs[0].MessageID}, Status: "aborted"})
	if h.call.Tasks()[0].Status != TaskStopped {
		t.Fatal("acknowledged input cancellation was not relayed")
	}
}

func TestNativeDelegationReconstructsFreshSpeechButNeverReplaysOldWork(t *testing.T) {
	h := newBridgeHarness(t)
	for _, fragment := range []realtime.Transcript{{Speaker: realtime.SpeakerAssistant, Text: "Which file?", StartMs: 0, EndMs: 100},
		{Speaker: realtime.SpeakerUser, Text: "README", StartMs: 100, EndMs: 400}, {Speaker: realtime.SpeakerUser, Text: " next", StartMs: 500, EndMs: 600}} {
		if err := h.call.AddTranscript(fragment); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.call.Delegate(context.Background(), realtime.Delegation{ID: "native-1", OffsetMs: 500}); err != nil {
		t.Fatal(err)
	}
	if h.inputs[0].Content != "README" || !strings.Contains(h.inputs[0].Context.Raw[bus.MetadataKeyCallTranscript], "Which file?") {
		t.Fatalf("rebuilt request: %+v", h.inputs[0])
	}
	// No fresh speech in [500,500): the diagnostic last group is not new work.
	if err := h.call.Delegate(context.Background(), realtime.Delegation{ID: "native-empty", OffsetMs: 500}); err != nil {
		t.Fatal(err)
	}
	if len(h.inputs) != 1 {
		t.Fatal("empty native delegation repeated a request")
	}
}

func TestPublisherFailureDoesNotCommitARevisionOrConsumeItsID(t *testing.T) {
	h := newBridgeHarness(t)
	h.publishError = errors.New("fixture unavailable")
	if err := h.call.Delegate(context.Background(), realtime.Delegation{ID: "retry", Text: "request"}); err == nil {
		t.Fatal("publication failure hidden")
	}
	if len(h.call.Tasks()) != 0 {
		t.Fatal("failed publication created a task")
	}
	h.publishError = nil
	h.delegate(t, "retry", "request")
	if len(h.inputs) != 1 || len(h.call.Tasks()) != 1 {
		t.Fatal("unaccepted delegation could not be retried")
	}
}

type completingSession struct {
	realtime.Session
	completed *[]string
}

func (s completingSession) CompleteDelegation(_ context.Context, id string) error {
	*s.completed = append(*s.completed, id)
	return nil
}

func TestStreamingDelegationsCompleteQuietlyOnlyAfterAcceptedCorrectionOrFinalResult(t *testing.T) {
	var completed []string
	h := newBridgeHarness(t, func(options *Options) {
		options.Talker = completingSession{Session: options.Talker, completed: &completed}
	})
	h.start(t)
	h.publishError = errors.New("unavailable")
	if err := h.call.Delegate(context.Background(), realtime.Delegation{ID: "d2", Text: "correction"}); err == nil {
		t.Fatal("failed publish accepted")
	}
	if len(completed) != 0 {
		t.Fatal("unaccepted correction completed the original delegation")
	}
	h.publishError = nil
	h.delegate(t, "d2", "Thursday, not Friday")
	if len(completed) != 1 || completed[0] != "d1" {
		t.Fatal("superseded async function left open")
	}
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentSteeringInjected, MessageIDs: []string{h.inputs[1].MessageID}})
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[1].MessageID}, Status: "completed", Content: "Thursday is ready"})
	if len(completed) != 2 || completed[1] != "d2" {
		t.Fatal("final async function left open")
	}
}
