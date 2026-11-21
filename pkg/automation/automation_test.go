package automation

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/session"
)

func TestStoreCreatesAuthenticatesAndRevokesTokenWithoutPersistingSecret(t *testing.T) {
	store := NewStore(t.TempDir())
	createdAt := time.Date(2026, time.October, 18, 12, 0, 0, 0, time.UTC)
	usedAt := createdAt.Add(time.Minute)
	store.now = func() time.Time { return createdAt }

	token, raw, err := store.Create("nightly reports")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if token.ID == "" || !strings.HasPrefix(raw, "compa_at_") {
		t.Fatalf("Create() = %#v, %q", token, raw)
	}
	data, err := os.ReadFile(filepath.Join(store.Home, FileName))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if strings.Contains(string(data), raw) {
		t.Fatal("token store persisted the raw secret")
	}

	listed, err := store.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listed) != 1 || listed[0].ID != token.ID || listed[0].LastUsedAt != nil {
		t.Fatalf("List() = %#v", listed)
	}

	store.now = func() time.Time { return usedAt }
	authenticated, err := store.Authenticate(raw)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if authenticated.ID != token.ID || authenticated.LastUsedAt == nil || !authenticated.LastUsedAt.Equal(usedAt) {
		t.Fatalf("Authenticate() = %#v", authenticated)
	}
	if _, err := store.Authenticate("compa_at_invalid"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Authenticate(invalid) error = %v, want ErrInvalidToken", err)
	}
	if err := store.Revoke(token.ID); err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}
	if _, err := store.Authenticate(raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Authenticate(revoked) error = %v, want ErrInvalidToken", err)
	}
}

func TestValidateTurnRequestAndSessionNamespace(t *testing.T) {
	req, err := ValidateTurnRequest(TurnRequest{
		ID:          "turn_123",
		TokenID:     "at_123",
		TokenName:   "Scheduled report",
		Session:     "reports:nightly",
		Message:     " summarize the previous day ",
		WaitSeconds: MaxWaitSeconds,
	})
	if err != nil {
		t.Fatalf("ValidateTurnRequest() error = %v", err)
	}
	if req.Message != "summarize the previous day" {
		t.Fatalf("normalized message = %q", req.Message)
	}
	firstKey := SessionKey(req.TokenID, req.Session)
	if !session.IsOpaqueSessionKey(firstKey) {
		t.Fatalf("SessionKey() = %q, want opaque key", firstKey)
	}
	if secondKey := SessionKey("at_other", req.Session); secondKey == firstKey {
		t.Fatal("SessionKey() shared a session between trigger tokens")
	}
	if got := WebSessionID(req.TokenID, req.Session); got != "automation:"+firstKey {
		t.Fatalf("WebSessionID() = %q", got)
	}

	for _, invalid := range []TurnRequest{
		{ID: "turn_123", TokenID: "at_123", TokenName: "token", Session: "bad session", Message: "hello"},
		{ID: "turn_123", TokenID: "at_123", TokenName: "token", Session: "valid", Message: "hello", WaitSeconds: MaxWaitSeconds + 1},
		{ID: "turn_123", TokenID: "at_123", TokenName: "token", Session: "valid", Message: ""},
	} {
		if _, err := ValidateTurnRequest(invalid); err == nil {
			t.Fatalf("ValidateTurnRequest(%#v) succeeded", invalid)
		}
	}
}
