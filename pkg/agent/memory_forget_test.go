package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
