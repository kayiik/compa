package agent

import (
	"context"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
)

func callMessage(content string) bus.InboundMessage {
	return bus.NormalizeInboundMessage(bus.InboundMessage{Content: content, Context: bus.InboundContext{
		Channel: "web", ChatID: "web:s1", SenderID: "owner", SenderIsOwner: true,
		Raw: map[string]string{bus.MetadataKeyOrigin: bus.OriginCall, bus.MetadataKeyCallID: "call-1"},
	}})
}

func TestCallSpeechCannotExecuteCommandsButScreenStopCan(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	al, _ := newApprovalTestLoop(t)
	for _, content := range []string{"/stop", "/clear", "/reload", "/switch model"} {
		if al.commandsAllowed(context.Background(), callMessage(content)) {
			t.Fatalf("speech command executed: %s", content)
		}
	}
	stop := callMessage("/stop")
	stop.Context.Raw[bus.MetadataKeyCallControl] = bus.CallControlStop
	if !al.commandsAllowed(context.Background(), stop) {
		t.Fatal("explicit Stop control refused")
	}
	if al.commandsAllowed(withScheduledTurn(context.Background()), stop) {
		t.Fatal("call marker bypassed scheduled-command policy")
	}
	stop.Content = "/clear"
	if al.commandsAllowed(context.Background(), stop) {
		t.Fatal("Stop marker granted other command authority")
	}
}

func TestCallSpeechNeverResolvesAnApproval(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	al, _ := newApprovalTestLoop(t)
	prompt := &operatorPrompt{kind: promptApproval, answer: make(chan promptAnswer, 1)}
	al.approvals.prompts.pending["approve1"] = prompt
	if _, handled := al.approvalReply(context.Background(), callMessage("/approve approve1")); !handled {
		t.Fatal("spoken approval was not refused")
	}
	select {
	case <-prompt.answer:
		t.Fatal("spoken approval resolved the tool request")
	default:
	}
	msg := callMessage("/approve approve1")
	msg.Context.Raw = nil // the normal typed/screen path remains valid
	if _, handled := al.approvalReply(context.Background(), msg); !handled {
		t.Fatal("owner approval stopped working")
	}
	select {
	case answer := <-prompt.answer:
		if !answer.approve {
			t.Fatal("screen approval denied")
		}
	default:
		t.Fatal("screen approval did not resolve")
	}
}

func TestCallQuestionAnswerTargetsItsAnnouncedPromptAndDropsStaleAnswers(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	al, _ := newApprovalTestLoop(t)
	prompt := &operatorPrompt{kind: promptQuestion, chat: chatKey("web", "web:s1", ""), questions: []bus.Question{colorQuestion(false)}, requestID: "runtime-q1", answer: make(chan promptAnswer, 1)}
	al.questions.prompts.pending["card1"] = prompt
	msg := callMessage("2")
	msg.Context.Raw[bus.MetadataKeyCallQuestionID] = "runtime-q1"
	if reply, handled := al.questionReply(context.Background(), msg); !handled || reply != questionAnsweredReply {
		t.Fatalf("voice answer = %q, %v", reply, handled)
	}
	answer := <-prompt.answer
	if len(answer.answers) != 1 || len(answer.answers[0].Selected) != 1 || answer.answers[0].Selected[0] != "Blue" {
		t.Fatalf("wrong answer: %+v", answer)
	}
	// A new question or a card answer must not turn the old voice answer into
	// a new task or an answer to the replacement prompt.
	replacement := &operatorPrompt{kind: promptQuestion, chat: prompt.chat, questions: prompt.questions, requestID: "runtime-q2", answer: make(chan promptAnswer, 1)}
	al.questions.prompts.pending["card2"] = replacement
	if reply, handled := al.questionReply(context.Background(), msg); !handled || reply != questionNotWaitingReply {
		t.Fatalf("stale answer escaped as work: %q, %v", reply, handled)
	}
	select {
	case <-replacement.answer:
		t.Fatal("old answer resolved a new question")
	default:
	}
}

func TestQuestionWaitingIsEmittedOnlyWhenTheAnswerRegistryIsReady(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	al, _ := newApprovalTestLoop(t)
	events, closeEvents := subscribeRuntimeEventsForTest(t, al, 8, runtimeevents.KindQuestionRequested, runtimeevents.KindQuestionWaiting, runtimeevents.KindQuestionResolved)
	defer closeEvents()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	inbound := &bus.InboundContext{Channel: "web", ChatID: "web:s1", SenderID: "owner", SenderIsOwner: true}
	done := askQuestionsInBackground(al, ctx, inbound, colorQuestion(false))
	requested := receiveRuntimeEvent(t, events)
	waiting := receiveRuntimeEvent(t, events)
	if requested.Kind != runtimeevents.KindQuestionRequested || waiting.Kind != runtimeevents.KindQuestionWaiting {
		t.Fatalf("request/readiness order: %s, %s", requested.Kind, waiting.Kind)
	}
	id := waiting.Payload.(QuestionRequestedPayload).QuestionID
	if _, _, ready := al.questions.prompts.questionForRequest(chatKey("web", "web:s1", ""), id); !ready {
		t.Fatal("question announced before its registry was ready")
	}
	msg := callMessage("Blue")
	msg.Context.Raw[bus.MetadataKeyCallQuestionID] = id
	if _, handled := al.questionReply(ctx, msg); !handled {
		t.Fatal("ready voice answer did not resolve")
	}
	if result := waitQuestionResult(t, done); result.outcome != bus.QuestionAnswered {
		t.Fatalf("question result: %+v", result)
	}
	if resolved := receiveRuntimeEvent(t, events); resolved.Kind != runtimeevents.KindQuestionResolved || resolved.Payload.(QuestionResolvedPayload).QuestionID != id {
		t.Fatalf("resolution correlation: %+v", resolved)
	}
}
