package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/providers"
)

func TestTemporaryChatOmitsMemoryFromThePrompt(t *testing.T) {
	workspace := identityTestWorkspace(t, "Body.")
	cb := NewContextBuilder(workspace)
	if !strings.Contains(cb.BuildSystemPrompt(), identityTestMemoryNote) {
		t.Fatal("memory should be in the prompt by default")
	}
	t.Setenv(tempChatEnv, "1")
	if prompt := NewContextBuilder(workspace).BuildSystemPrompt(); strings.Contains(prompt, identityTestMemoryNote) {
		t.Fatalf("a temporary chat must not read memory:\n%s", prompt)
	}
}

func TestPromptRequestCanSuppressMemoryPerTurn(t *testing.T) {
	workspace := identityTestWorkspace(t, "Private memory.")
	cb := NewContextBuilder(workspace)
	normal := cb.BuildMessagesFromPrompt(PromptBuildRequest{CurrentMessage: "normal"})
	if !strings.Contains(normal[0].Content, identityTestMemoryNote) {
		t.Fatal("normal turn lost memory context")
	}
	temporary := cb.BuildMessagesFromPrompt(PromptBuildRequest{
		CurrentMessage: "temporary",
		Temporary:      true,
	})
	if strings.Contains(temporary[0].Content, identityTestMemoryNote) {
		t.Fatalf("temporary turn read memory:\n%s", temporary[0].Content)
	}
}

func TestTemporaryChatDoesNotReadOrWriteSessionHistory(t *testing.T) {
	t.Setenv(tempChatEnv, "1")
	cfg := &config.Config{
		Agents: config.AgentsConfig{
			Defaults: config.AgentDefaults{
				Workspace:         t.TempDir(),
				ModelName:         "test-model",
				MaxTokens:         4096,
				MaxToolIterations: 3,
			},
		},
	}
	provider := &scriptedProvider{
		step: func(_ int, _ []providers.Message) (*providers.LLMResponse, error) {
			return &providers.LLMResponse{Content: "temporary answer"}, nil
		},
	}
	al := NewAgentLoop(cfg, bus.NewMessageBus(), provider)
	t.Cleanup(al.Close)

	agent := al.GetRegistry().GetDefaultAgent()
	if agent == nil {
		t.Fatal("default agent is missing")
	}
	sessionKey := "compita:temporary"
	existing := []providers.Message{
		{Role: "user", Content: "previous secret"},
		{Role: "assistant", Content: "previous answer"},
	}
	agent.Sessions.SetHistory(sessionKey, existing)

	_, err := al.runAgentLoop(context.Background(), agent, processOptions{
		Dispatch: DispatchRequest{
			SessionKey:  sessionKey,
			UserMessage: "temporary question",
			InboundContext: &bus.InboundContext{
				Channel: "cli",
				ChatID:  "direct",
			},
		},
		DefaultResponse: defaultResponse,
		EnableSummary:   true,
	})
	if err != nil {
		t.Fatalf("temporary turn failed: %v", err)
	}

	got := agent.Sessions.GetHistory(sessionKey)
	if len(got) != len(existing) ||
		got[0].Content != existing[0].Content ||
		got[1].Content != existing[1].Content {
		t.Fatalf("temporary turn changed session history: %#v", got)
	}
	prompt := provider.prompt(1)
	if strings.Contains(prompt, "previous secret") || strings.Contains(prompt, "previous answer") {
		t.Fatalf("temporary prompt read existing history:\n%s", prompt)
	}
	if !strings.Contains(prompt, "temporary question") {
		t.Fatalf("temporary prompt omitted the current question:\n%s", prompt)
	}
}

func TestMemoryStoreForgetLongTermAndAll(t *testing.T) {
	workspace := t.TempDir()
	store := NewMemoryStore(workspace)
	if err := os.WriteFile(store.memoryFile, []byte("# Memory\nsecret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.memoryDir, 0o755); err != nil {
		t.Fatal(err)
	}
	daily := filepath.Join(store.memoryDir, "20261206.md")
	if err := os.WriteFile(daily, []byte("daily"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.ForgetLongTerm(); err != nil {
		t.Fatal(err)
	}
	if got := store.ReadLongTerm(); got != "" {
		t.Fatalf("long-term memory remained: %q", got)
	}
	if _, err := os.Stat(daily); err != nil {
		t.Fatalf("ForgetLongTerm removed the daily note: %v", err)
	}
	if err := store.ForgetAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.memoryDir); !os.IsNotExist(err) {
		t.Fatalf("memory directory remained after ForgetAll: %v", err)
	}
}
