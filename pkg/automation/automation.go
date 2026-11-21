// Package automation defines the launcher-to-gateway contract for main-agent
// automation turns and stores the launcher's trigger tokens.
package automation

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/fileutil"
	"github.com/kayiik/compa/pkg/session"
)

const (
	// FileName is the private token store in the Compa home directory.
	FileName = "automation-tokens.json"

	// GatewayPathPrefix is mounted only on the gateway's loopback control
	// server. The launcher authenticates public trigger tokens before it calls
	// this path with the gateway control token.
	GatewayPathPrefix = "/internal/automation/"
	GatewayTurnsPath  = "/internal/automation/turns"

	MaxWaitSeconds   = 300
	MaxSessionLength = 128
	MaxMessageLength = 64 << 10
	MaxNameLength    = 80
)

const (
	StatusQueued          = "queued"
	StatusRunning         = "running"
	StatusWaitingApproval = "waiting_approval"
	StatusWaitingInput    = "waiting_input"
	StatusCompleted       = "completed"
	StatusFailed          = "failed"
	StatusAborted         = "aborted"
)

var (
	ErrInvalidToken = errors.New("automation: invalid token")
	ErrNotFound     = errors.New("automation: token not found")
)

// Token is the non-secret token data the dashboard may show.
type Token struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

type storedToken struct {
	Token
	Hash string `json:"hash"`
}

type state struct {
	Tokens []storedToken `json:"tokens"`
}

// Store owns trigger tokens for one Compa home. Raw tokens are generated only
// at creation and are never written to disk.
type Store struct {
	Home string
	now  func() time.Time
}

// NewStore returns a token store rooted at home.
func NewStore(home string) *Store {
	return &Store{Home: home, now: time.Now}
}

func (s *Store) path() (string, error) {
	if strings.TrimSpace(s.Home) == "" {
		return "", errors.New("automation: the Compa home is required")
	}
	return filepath.Join(s.Home, FileName), nil
}

// List returns active tokens without their hashes.
func (s *Store) List() ([]Token, error) {
	path, err := s.path()
	if err != nil {
		return nil, err
	}
	st, err := load(path)
	if err != nil {
		return nil, err
	}
	tokens := make([]Token, 0, len(st.Tokens))
	for _, token := range st.Tokens {
		tokens = append(tokens, publicToken(token))
	}
	return tokens, nil
}

// Create creates a named token and returns its raw secret exactly once.
func (s *Store) Create(name string) (Token, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return Token{}, "", err
	}
	secret, hash, err := newSecret()
	if err != nil {
		return Token{}, "", err
	}
	record := storedToken{
		Token: Token{
			ID:        newID("at"),
			Name:      name,
			CreatedAt: s.now().UTC(),
		},
		Hash: hash,
	}
	if err := s.update(func(st *state) error {
		for _, existing := range st.Tokens {
			if existing.ID == record.ID {
				return errors.New("automation: token id collision")
			}
		}
		st.Tokens = append(st.Tokens, record)
		return nil
	}); err != nil {
		return Token{}, "", err
	}
	return publicToken(record), secret, nil
}

// Authenticate verifies rawToken and records its most recent use. The caller
// receives no hash and can safely forward only the resulting ID/name.
func (s *Store) Authenticate(rawToken string) (Token, error) {
	hash := hashSecret(strings.TrimSpace(rawToken))
	var matched Token
	err := s.update(func(st *state) error {
		match := -1
		for i := range st.Tokens {
			// Hashes always have the same encoded length. Continue scanning after
			// a match so the lookup does not expose which record matched.
			if subtle.ConstantTimeCompare([]byte(st.Tokens[i].Hash), []byte(hash)) == 1 {
				match = i
			}
		}
		if match < 0 {
			return ErrInvalidToken
		}
		now := s.now().UTC()
		st.Tokens[match].LastUsedAt = &now
		matched = publicToken(st.Tokens[match])
		return nil
	})
	if err != nil {
		return Token{}, err
	}
	return matched, nil
}

// Revoke removes a token permanently.
func (s *Store) Revoke(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrNotFound
	}
	return s.update(func(st *state) error {
		for i := range st.Tokens {
			if st.Tokens[i].ID != id {
				continue
			}
			st.Tokens = append(st.Tokens[:i], st.Tokens[i+1:]...)
			return nil
		}
		return ErrNotFound
	})
}

func (s *Store) update(change func(*state) error) error {
	path, err := s.path()
	if err != nil {
		return err
	}
	return config.WithFileLock(path, func() error {
		st, err := load(path)
		if err != nil {
			return err
		}
		if err := change(&st); err != nil {
			return err
		}
		data, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return fmt.Errorf("automation: encode token store: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("automation: create token directory: %w", err)
		}
		return fileutil.WriteFileAtomic(path, data, 0o600)
	})
}

func load(path string) (state, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state{Tokens: []storedToken{}}, nil
	}
	if err != nil {
		return state{}, fmt.Errorf("automation: read token store: %w", err)
	}
	var st state
	if err := json.Unmarshal(data, &st); err != nil {
		return state{}, fmt.Errorf("automation: parse token store: %w", err)
	}
	if st.Tokens == nil {
		st.Tokens = []storedToken{}
	}
	return st, nil
}

func publicToken(token storedToken) Token {
	view := token.Token
	if token.LastUsedAt != nil {
		at := *token.LastUsedAt
		view.LastUsedAt = &at
	}
	return view
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("automation: token name is required")
	}
	if len([]rune(name)) > MaxNameLength {
		return "", fmt.Errorf("automation: token name must be at most %d characters", MaxNameLength)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.New("automation: token name contains a control character")
		}
	}
	return name, nil
}

func newSecret() (string, string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", "", fmt.Errorf("automation: generate token: %w", err)
	}
	secret := "compa_at_" + base64.RawURLEncoding.EncodeToString(bytes)
	return secret, hashSecret(secret), nil
}

func newID(prefix string) string {
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + base64.RawURLEncoding.EncodeToString(bytes)
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// TurnRequest is the trusted launcher-to-gateway request. Token fields are
// populated by the launcher only after it validates the public bearer token.
type TurnRequest struct {
	ID          string `json:"id"`
	TokenID     string `json:"token_id"`
	TokenName   string `json:"token_name"`
	Session     string `json:"session"`
	Message     string `json:"message"`
	WaitSeconds int    `json:"wait_seconds,omitempty"`
}

// TurnStatus is returned by the public POST and poll endpoints.
type TurnStatus struct {
	TurnID string `json:"turn_id"`
	Status string `json:"status"`
	Reply  string `json:"reply,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ValidateTurnRequest normalizes and validates a request before the gateway
// puts it onto the agent bus.
func ValidateTurnRequest(req TurnRequest) (TurnRequest, error) {
	req.ID = strings.TrimSpace(req.ID)
	req.TokenID = strings.TrimSpace(req.TokenID)
	req.TokenName = strings.TrimSpace(req.TokenName)
	req.Session = strings.TrimSpace(req.Session)
	req.Message = strings.TrimSpace(req.Message)
	if !validID(req.ID) || req.TokenID == "" || req.TokenName == "" {
		return TurnRequest{}, errors.New("automation: invalid trusted request")
	}
	if !validSession(req.Session) {
		return TurnRequest{}, fmt.Errorf("automation: session must be 1-%d letters, numbers, dots, colons, dashes or underscores", MaxSessionLength)
	}
	if req.Message == "" {
		return TurnRequest{}, errors.New("automation: message is required")
	}
	if len([]byte(req.Message)) > MaxMessageLength {
		return TurnRequest{}, fmt.Errorf("automation: message must be at most %d bytes", MaxMessageLength)
	}
	if req.WaitSeconds < 0 || req.WaitSeconds > MaxWaitSeconds {
		return TurnRequest{}, fmt.Errorf("automation: wait_seconds must be between 0 and %d", MaxWaitSeconds)
	}
	return req, nil
}

// NewTurnID creates a correlation ID safe for URLs and runtime message IDs.
func NewTurnID() string { return newID("turn") }

// SessionKey maps an external session into a token-owned opaque key. Trigger
// tokens must not share conversation state merely by choosing the same name.
func SessionKey(tokenID, sessionName string) string {
	return session.BuildOpaqueSessionKey("automation:" + tokenID + ":" + sessionName)
}

// WebSessionID is the synthetic web session that keeps automation history in
// the existing web-session store.
func WebSessionID(tokenID, sessionName string) string {
	return "automation:" + SessionKey(tokenID, sessionName)
}

// Origin returns the persisted, human-readable source label.
func Origin(tokenName string) string { return "automation:" + tokenName }

func validID(id string) bool {
	if len(id) == 0 || len(id) > 96 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func validSession(session string) bool {
	if len(session) == 0 || len(session) > MaxSessionLength {
		return false
	}
	for _, r := range session {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '.' && r != ':' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// IsTerminal reports whether a turn will not produce any more state changes.
func IsTerminal(status string) bool {
	switch status {
	case StatusCompleted, StatusFailed, StatusAborted:
		return true
	default:
		return false
	}
}
