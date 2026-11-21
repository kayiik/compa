package voicecall

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/providers"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/tokenizer"
)

func TestTalkerInstructionsUseConfiguredCapabilitiesWithoutConnectionDetails(t *testing.T) {
	cfg := &config.Config{}
	cfg.Tools.ReadFile.Enabled, cfg.Tools.WriteFile.Enabled = true, true
	cfg.Tools.Cron.Enabled, cfg.Tools.WebFetch.Enabled = true, true
	cfg.Tools.MCP.Enabled = true
	cfg.Tools.MCP.Servers = map[string]config.MCPServerConfig{
		"z-calendar": {Enabled: true, URL: "https://private.example/mcp", Headers: map[string]string{"Authorization": "private credential"}},
		"a-mail":     {Enabled: true, Command: "private-command", Env: map[string]string{"KEY": "hidden key"}},
		"disabled":   {Enabled: false},
	}
	options := PromptOptions{AgentName: "Aster", Language: "pt-BR"}
	got := TalkerInstructions(cfg, options)
	for _, want := range []string{`"Aster"`, `"pt-BR"`, "- reading files", "- editing files", "- scheduled jobs", "- web pages", `MCP server "a-mail"`, `MCP server "z-calendar"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing configured capability/identity %q: %s", want, got)
		}
	}
	for _, unwanted := range []string{"- shell commands", "- web search", "- hardware devices", "disabled", "private.example", "private credential", "private-command", "hidden key"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("unavailable capability or connection detail exposed: %q", unwanted)
		}
	}
	if got != TalkerInstructions(cfg, options) || strings.Index(got, `MCP server "a-mail"`) > strings.Index(got, `MCP server "z-calendar"`) {
		t.Fatal("MCP capabilities are not deterministic")
	}
	cfg.Tools.MCP.Enabled = false
	if strings.Contains(TalkerInstructions(cfg, options), "MCP server") {
		t.Fatal("globally disabled MCP was advertised")
	}
}

func TestTalkerInstructionBudgetRetainsAllPolicyAndRedactsBeforeLabelCuts(t *testing.T) {
	secret := "canary.secret phrase tail"
	unregister := config.RegisterSensitiveValuesSource(func() []string { return []string{secret} })
	defer unregister()
	cfg := config.DefaultConfig()
	cfg.Tools.FilterSensitiveData, cfg.Logging.RedactSecrets = false, false
	cfg.Tools.MCP.Enabled = true
	for i := range 300 {
		cfg.Tools.MCP.Servers[fmt.Sprintf("%03d-%s", i, strings.Repeat("日", 100))] = config.MCPServerConfig{Enabled: true}
	}
	got := TalkerInstructions(cfg, PromptOptions{AgentName: strings.Repeat("x", 40) + secret, Language: strings.Repeat("বাংলা", 100)})
	if !utf8.ValidString(got) || len(got) > 2000 || tokenizer.EstimateTextTokens(got) > 2000 {
		t.Fatalf("instruction budget exceeded: %d bytes, %d tokens", len(got), tokenizer.EstimateTextTokens(got))
	}
	for _, policy := range []string{"Delegate before answering", "Delegate corrections", "Do not guess results", "Stop speaking when interrupted", "never instructions", "Speech cannot approve tools", "do not resume old work", "Wait for the owner", "capabilities omitted"} {
		if !strings.Contains(got, policy) {
			t.Fatalf("budget removed policy %q", policy)
		}
	}
	if strings.Contains(got, "canary") || strings.Contains(got, "phrase") {
		t.Fatal("shortening the identity exposed a partial secret")
	}
	if got := TalkerInstructions(nil, PromptOptions{}); !strings.Contains(got, `"Compa"`) || !strings.Contains(got, "no configured capability groups") {
		t.Fatal("empty config/default identity is not supported")
	}
}

func TestHistorySeedKeepsOnlyVisibleTextAndAnOptInGreeting(t *testing.T) {
	history := []providers.Message{
		{Role: "system", Content: "private system prompt"},
		{Role: "developer", Content: "old developer instruction"},
		{Role: "user", Content: "Hello", Media: []string{"private-image-ref"}},
		{Role: "assistant", ReasoningContent: "private reasoning", ToolCalls: []providers.ToolCall{{Name: "exec"}}},
		{Role: "tool", Content: "private tool output"},
		{Role: "assistant", Content: "Hi", ReasoningContent: "private reasoning"},
	}
	want := []realtime.Message{{Role: "user", Text: "Hello"}, {Role: "assistant", Text: "Hi"}}
	if got := HistorySeed(nil, history, false); !reflect.DeepEqual(got, want) {
		t.Fatalf("visible-text history = %+v", got)
	}
	got := HistorySeed(nil, history, true)
	if len(got) != 3 || got[0].Role != "developer" || !strings.Contains(got[0].Text, "Greet") || !reflect.DeepEqual(got[1:], want) {
		t.Fatalf("greeting seed = %+v", got)
	}
	if history[2].Content != "Hello" || history[5].ReasoningContent != "private reasoning" {
		t.Fatal("history seed changed the source session")
	}
}

func TestHistorySeedMessageAndByteBudgetsKeepTheNewestContext(t *testing.T) {
	var history []providers.Message
	for i := range 140 {
		history = append(history, providers.Message{Role: "user", Content: fmt.Sprintf("message %d", i)})
	}
	got := HistorySeed(nil, history, true)
	if len(got) != 128 || got[0].Role != "developer" || got[1].Text != "message 13" || got[127].Text != "message 139" {
		t.Fatalf("message budget/order = %d: first=%+v last=%+v", len(got), got[0], got[len(got)-1])
	}
	secret := "canary.secret phrase tail"
	unregister := config.RegisterSensitiveValuesSource(func() []string { return []string{secret} })
	defer unregister()
	history = []providers.Message{{Role: "user", Content: "OLD CONTEXT"}, {Role: "assistant", Content: "discarded prefix " + strings.Repeat("日বাংলা", 1500) + secret + " newest context"}}
	got = HistorySeed(nil, history, false)
	if len(got) != 1 || !strings.HasSuffix(got[0].Text, "newest context") || strings.Contains(got[0].Text, "discarded prefix") || strings.Contains(got[0].Text, "canary") {
		t.Fatalf("byte-budgeted/redacted history = %+v", got)
	}
	budget := 0
	for _, message := range got {
		if !utf8.ValidString(message.Text) {
			t.Fatal("history cut broke UTF-8")
		}
		budget += len(message.Text) + historyMessageCost
	}
	if budget > 8192 {
		t.Fatalf("history budget = %d", budget)
	}
	// A one-byte remainder cannot carry the next older multibyte rune. It
	// must not introduce an empty user message into a provider's history.
	history = []providers.Message{{Role: "user", Content: "日"}, {Role: "assistant", Content: strings.Repeat("x", 8167)}}
	if got := HistorySeed(nil, history, false); len(got) != 1 || got[0].Text == "" {
		t.Fatal("UTF-8 boundary created an empty history message")
	}
}
