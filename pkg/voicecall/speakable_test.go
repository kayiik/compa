package voicecall

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/logger"
	"github.com/kayiik/compa/pkg/tokenizer"
)

func TestAppendContentShapesReferenceText(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	for _, tc := range []struct{ markdown, want string }{
		{"# Heading\nSome **bold**, __strong__ and `code`, see [the docs](https://example.test).", "Result: Heading Some bold, strong and code, see the docs."},
		{"Before.\n```go\nsecret_code()\n```\nAfter.", "Result: Before. (code on screen) After."},
		{"Before.\n```go\nunclosed", "Result: Before. (code on screen)"},
		{"````\n```\nnot spoken\n````\n*one* _two_", "Result: (code on screen) one two"},
		{"Name | Value\n--- | ---\nA | 3\n\nDone.", "Result: (a table on screen) Done."},
		{"- first\n2. second\n> quoted\n@artifact {\"private\":true}", "Result: first second quoted"},
	} {
		if got := AppendContent(nil, Result, tc.markdown, 450); got != tc.want {
			t.Fatalf("%q => %q, want %q", tc.markdown, got, tc.want)
		}
	}
}

func TestAppendContentRedactsShortAndNewlyRegisteredSecretsEvenWhenFilteringIsOff(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	secret := "voice-canary-secret-1"
	unregister := config.RegisterSensitiveValuesSource(func() []string { return []string{secret} })
	defer unregister()
	logger.SetRedaction(false)
	defer logger.SetRedaction(true)
	cfg := &config.Config{}
	for _, current := range []string{secret, "voice-canary-secret-2"} {
		secret = current
		got := AppendContent(cfg, Progress, "Using "+secret, 450)
		if strings.Contains(got, secret) || !strings.Contains(got, "[FILTERED]") {
			t.Fatalf("secret escaped shaping: %q", got)
		}
	}
}

func TestAppendBudgetIncludesPrefixMarkerAndPreservesUTF8(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	for _, text := range []string{strings.Repeat("A complete sentence. ", 100), strings.Repeat("你好，这是一个结果。", 100), strings.Repeat("বাংলা উত্তর ", 100)} {
		got := AppendContent(nil, Question, text, 450)
		if len(got) > 450 || tokenizer.EstimateTextTokens(got) > 450 || !utf8.ValidString(got) || !strings.HasPrefix(got, "Question: ") || !strings.HasSuffix(got, moreOnScreen) {
			t.Fatalf("invalid shaped budget: bytes=%d estimated=%d text=%q", len(got), tokenizer.EstimateTextTokens(got), got)
		}
	}
	for _, limit := range []int{1, 8, 32} {
		if got := AppendContent(nil, Result, strings.Repeat("long ", 200), limit); len(got) > limit || !utf8.ValidString(got) {
			t.Fatalf("small limit %d: %q", limit, got)
		}
	}
}
