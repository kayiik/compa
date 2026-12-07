package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/providers"
)

func TestVoiceCallPromptIsDynamicAndOnlyEnabledByCurrentCallInput(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	t.Setenv("COMPA_BUILTIN_SKILLS", t.TempDir())
	cb := NewContextBuilder(t.TempDir())
	agent := &AgentInstance{ID: "test", ContextBuilder: cb}
	msg := callMessage("check the plan")
	msg.Context.Raw[bus.MetadataKeyCallTranscript] = "Owner: Thursday\nCompa (voice): Which file?"
	for _, fromCall := range []bool{true, false} {
		inbound := msg.Context
		if !fromCall {
			inbound.Raw = nil
		}
		opts := processOptions{Dispatch: DispatchRequest{SessionKey: "call-prompt", InboundContext: &inbound}}
		ts := newTurnState(agent, opts, turnEventScope{})
		for _, req := range []PromptBuildRequest{
			promptBuildRequestForTurn(ts, nil, "", msg.Content, nil, config.DefaultConfig()),
			promptBuildRequestForProcessOptions(agent, opts, nil, "", msg.Content, nil),
		} {
			messages := cb.BuildMessagesFromPrompt(req)
			if strings.Contains(messages[0].Content, "## Voice call") != fromCall {
				t.Fatalf("call section present=%v, want %v", !fromCall, fromCall)
			}
			for _, part := range messages[0].SystemParts {
				if part.PromptSource == string(PromptSourceVoiceCall) {
					if part.CacheControl != nil || !strings.Contains(part.Text, "ask_user") || !strings.Contains(part.Text, "stop work") || !strings.Contains(part.Text, `Thursday\nCompa`) {
						t.Fatalf("call policy lost context/safety or was cached: %+v", part)
					}
				}
			}
			if messages[len(messages)-1].Content != msg.Content {
				t.Fatal("voice context changed the stored/current owner request")
			}
		}
	}
	if strings.Contains(cb.BuildSystemPromptWithCache(), "## Voice call") {
		t.Fatal("call context contaminated the cached system prompt")
	}
	// A typed continuation of a previous call turn must not inherit its origin.
	opts := processOptions{Dispatch: DispatchRequest{InboundContext: &msg.Context}, InitialSteeringMessages: []providers.Message{{Role: "user", Content: "typed follow-up"}}}
	if voiceCallContextForOptions(opts) != nil {
		t.Fatal("typed continuation inherited the old call prompt")
	}
}

func TestVoiceCallTranscriptIsBoundedQuotedReferenceAndTransient(t *testing.T) {
	call := &providers.VoiceCallContext{Transcript: strings.Repeat("\n\t日", 1000) + `newest "quoted" context`}
	part := voiceCallPromptPart(call)
	if err := NewPromptRegistry().ValidatePart(part); err != nil {
		t.Fatal(err)
	}
	encoded := strings.TrimPrefix(part.Content, voiceCallPolicy)
	var text string
	if err := json.Unmarshal([]byte(encoded), &text); err != nil || !utf8.ValidString(text) || len(encoded) > 2000 || !strings.HasSuffix(text, `newest "quoted" context`) {
		t.Fatalf("quoted transcript: bytes=%d, valid=%v, error=%v", len(encoded), utf8.ValidString(text), err)
	}
	message := providers.Message{Role: "user", Content: "plain request", VoiceCall: call}
	cloned := cloneProviderMessages([]providers.Message{message})
	cloned[0].VoiceCall.Transcript = "changed copy"
	if call.Transcript == "changed copy" {
		t.Fatal("hook snapshot shares live call context")
	}
	data, err := json.Marshal(message)
	if err != nil || strings.Contains(string(data), "VoiceCall") || strings.Contains(string(data), "quoted") {
		t.Fatalf("transient call context escaped into session JSON: %s, %v", data, err)
	}
}

type callPromptProvider struct {
	first func()
	seen  [][]providers.Message
}

func (*callPromptProvider) GetDefaultModel() string { return "test-model" }
func (p *callPromptProvider) Chat(_ context.Context, messages []providers.Message, _ []providers.ToolDefinition, _ string, _ map[string]any) (*providers.LLMResponse, error) {
	p.seen = append(p.seen, cloneProviderMessages(messages))
	if len(p.seen) == 1 && p.first != nil {
		p.first()
	}
	return &providers.LLMResponse{Content: "Done."}, nil
}

func TestVoiceCallPromptFollowsAppliedSteeringAndNotLaterTypedHistory(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	provider := &callPromptProvider{}
	al, _ := newDispatchTestLoop(t, provider)
	agent := al.GetRegistry().GetDefaultAgent()
	provider.first = func() {
		msg := callMessage("Thursday, not Friday")
		msg.Context.Raw[bus.MetadataKeyCallTranscript] = "Owner: latest call context"
		if done := al.claimOrSteer(context.Background(), msg, "call-steering", agent.ID, false); done != nil {
			t.Error("correction started a parallel worker")
		}
	}
	_, err := al.runAgentLoop(context.Background(), agent, processOptions{Dispatch: DispatchRequest{SessionKey: "call-steering", UserMessage: "Friday", InboundContext: &bus.InboundContext{Channel: "web", ChatID: "web:s1", SenderID: "owner", SenderIsOwner: true}}, SkipInitialSteeringPoll: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.seen) != 2 || strings.Contains(provider.seen[0][0].Content, "## Voice call") || !strings.Contains(provider.seen[1][0].Content, "latest call context") {
		t.Fatalf("applied call correction did not update the live prompt: %d calls", len(provider.seen))
	}
	for _, message := range agent.Sessions.GetHistory("call-steering") {
		if strings.Contains(message.Content, "## Voice call") || strings.Contains(message.Content, "latest call context") {
			t.Fatal("call prompt was persisted as a user request")
		}
	}
	provider.first = nil
	_, err = al.runAgentLoop(context.Background(), agent, processOptions{Dispatch: DispatchRequest{SessionKey: "call-steering", UserMessage: "ordinary typed follow-up"}})
	if err != nil {
		t.Fatal(err)
	}
	last := provider.seen[len(provider.seen)-1]
	if strings.Contains(last[0].Content, "## Voice call") {
		t.Fatal("historical call metadata activated the next typed turn")
	}
}

func TestVoiceCallSteeringReplacesContextAndKeepsSystemRepresentationsTogether(t *testing.T) {
	ts := &turnState{}
	messages := []providers.Message{{Role: "user", Content: "typed request"}}
	pending := []providers.Message{{VoiceCall: &providers.VoiceCallContext{Transcript: "old call context"}}}
	if !ts.applyVoiceCallSteering(&messages, pending) || len(messages) != 2 || messages[0].Role != "system" {
		t.Fatal("promptless typed turn did not gain its call section")
	}
	pending[0].VoiceCall.Transcript = "new call context"
	if ts.applyVoiceCallSteering(&messages, pending) || len(messages[0].SystemParts) != 1 || strings.Contains(messages[0].Content, "old call context") || !strings.Contains(messages[0].SystemParts[0].Text, "new call context") {
		t.Fatal("call context was duplicated or structured/text prompts diverged")
	}
}
