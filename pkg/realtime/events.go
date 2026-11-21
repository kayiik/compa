package realtime

// Event is a normalized provider event. Closed is terminal on confirmed
// closure. An aborted transport may close Events without a terminal event.
type Event interface{ realtimeEvent() }

type Speaker string

const (
	SpeakerUser      Speaker = "owner"
	SpeakerAssistant Speaker = "assistant"
)

type Started struct{ SessionID string }
type Transcript struct {
	Speaker        Speaker
	Text           string
	StartMs, EndMs int64
}
type Audio struct{ PCM []byte }
type Interrupted struct{}
type Delegation struct {
	ID       string
	OffsetMs int64
	Text     string // native delegations can omit text; the bridge reconstructs it
}
type Usage struct{ Seconds float64 }

// TokenUsage is a provider snapshot, not cumulative voice-duration billing.
// Preserve snapshots separately: prompt/context counts can decrease or reset.
type TokenUsage struct {
	PromptTokens   int64 `json:"prompt_tokens"`
	ResponseTokens int64 `json:"response_tokens"`
	TotalTokens    int64 `json:"total_tokens"`
	CachedTokens   int64 `json:"cached_tokens,omitempty"`
	ThoughtTokens  int64 `json:"thought_tokens,omitempty"`
}
type Error struct {
	Code, Message    string
	Fatal, Retryable bool
}
type Closed struct {
	Reason string
	Usage  Usage
}

func (Started) realtimeEvent()     {}
func (Transcript) realtimeEvent()  {}
func (Audio) realtimeEvent()       {}
func (Interrupted) realtimeEvent() {}
func (Delegation) realtimeEvent()  {}
func (Usage) realtimeEvent()       {}
func (TokenUsage) realtimeEvent()  {}
func (Error) realtimeEvent()       {}
func (Closed) realtimeEvent()      {}

func (e Error) Error() string {
	if e.Message == "" {
		return "realtime: " + e.Code
	}
	return "realtime: " + e.Code + ": " + e.Message
}
