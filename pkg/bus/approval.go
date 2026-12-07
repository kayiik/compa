package bus

import "time"

// An approval the agent asks the owner about. A channel that shows
// approvals (channels.ApprovalPresenter) gets it as it is; others get it as
// the text the agent has always posted.
type ApprovalPrompt struct {
	// ID names the prompt in its answer.
	ID string `json:"approval_id"`
	// Tool is the tool's display name, Summary says what it wants to do, and
	// Arguments is the redacted call as JSON, shortened for display.
	Tool      string `json:"tool"`
	Summary   string `json:"summary"`
	Arguments string `json:"arguments"`
	// ExpiresAt is when the agent stops waiting.
	ExpiresAt time.Time `json:"expires_at"`
}

// Approval outcomes, as a channel that shows approvals is told.
const (
	ApprovalAnswered = "answered"
	ApprovalDenied   = "denied"
	ApprovalExpired  = "expired"
	// ApprovalEnded: the turn that asked ended before an answer.
	ApprovalEnded = "ended"
)
