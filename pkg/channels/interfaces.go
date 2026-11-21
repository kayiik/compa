package channels

import (
	"context"

	"github.com/kayiik/compa/pkg/bus"
)

// TypingCapable — channels that can show a typing/thinking indicator.
// StartTyping begins the indicator and returns a stop function.
// The stop function MUST be idempotent and safe to call multiple times.
type TypingCapable interface {
	StartTyping(ctx context.Context, chatID string) (stop func(), err error)
}

// MessageEditor — channels that can edit an existing message.
// messageID is always string; channels convert platform-specific types internally.
type MessageEditor interface {
	EditMessage(ctx context.Context, chatID string, messageID string, content string) error
}

// MessageEditorWithPayload extends MessageEditor for channels that can update
// structured message metadata in addition to plain text content.
type MessageEditorWithPayload interface {
	EditMessageWithPayload(
		ctx context.Context,
		chatID string,
		messageID string,
		payload map[string]any,
	) error
}

// MessageDeleter — channels that can delete a message by ID.
type MessageDeleter interface {
	DeleteMessage(ctx context.Context, chatID string, messageID string) error
}

// ReactionCapable — channels that can add a reaction (e.g. 👀) to an inbound message.
// ReactToMessage adds a reaction and returns an undo function to remove it.
// The undo function MUST be idempotent and safe to call multiple times.
type ReactionCapable interface {
	ReactToMessage(ctx context.Context, chatID, messageID string) (undo func(), err error)
}

// PlaceholderCapable — channels that can send a placeholder message
// (e.g. "Thinking... 💭") that will later be edited to the actual response.
// The channel MUST also implement MessageEditor for the placeholder to be useful.
// SendPlaceholder returns the platform message ID of the placeholder so that
// Manager.preSend can later edit it via MessageEditor.EditMessage.
type PlaceholderCapable interface {
	SendPlaceholder(ctx context.Context, chatID string) (messageID string, err error)
}

// StreamingCapable — channels that can show partial LLM output in real-time.
// The channel SHOULD gracefully degrade if the platform rejects streaming
// (e.g. a bot lacking edit permission). In that case, Update becomes a no-op
// and Finalize still delivers the final message.
type StreamingCapable interface {
	BeginStream(ctx context.Context, chatID string) (Streamer, error)
}

// Streamer is defined in pkg/bus to avoid circular imports.
// This alias keeps channel implementations using channels.Streamer unchanged.
type Streamer = bus.Streamer

// PlaceholderRecorder is injected into channels by Manager.
// Channels call these methods on inbound to register typing/placeholder state.
// Manager uses the registered state on outbound to stop typing and edit placeholders.
type PlaceholderRecorder interface {
	RecordPlaceholder(channel, chatID, placeholderID string)
	RecordTypingStop(channel, chatID string, stop func())
	RecordReactionUndo(channel, chatID string, undo func())
}

// TurnObserver is implemented by channels that tell their clients when a
// turn answering one of their chats starts and ends, such as the web chat.
// The manager calls it in order with the chat's other outbound messages:
// TurnEnded comes after every message of the turn's reply.
type TurnObserver interface {
	TurnStarted(ctx context.Context, chatID string, turn bus.TurnNotice) error
	TurnEnded(ctx context.Context, chatID string, turn bus.TurnNotice) error
}

// VoiceTranscriptObserver updates a recorded message in its originating chat.
// A transcription is metadata on the owner's message, not an assistant reply.
type VoiceTranscriptObserver interface {
	VoiceTranscribed(ctx context.Context, chatID string, result bus.VoiceTranscript) error
}

// QuestionPresenter is implemented by channels that show the agent's
// questions with their choices and send the owner's answers back, such as the
// web chat. Other channels get the questions as a numbered text message.
type QuestionPresenter interface {
	// ShowQuestion shows prompt in chatID, and keeps showing it to clients
	// that join the chat, until QuestionResolved. respond delivers an answer
	// or a cancel; only the owner's may be delivered.
	ShowQuestion(ctx context.Context, chatID string, prompt bus.QuestionPrompt, respond QuestionResponder) error
	// QuestionResolved tells the chat that the prompt id no longer waits,
	// with a bus.Question* outcome.
	QuestionResolved(ctx context.Context, chatID, id, outcome string)
}

// QuestionResponder delivers the owner's answers to a question prompt, one
// per question in order, or cancels it when cancel is set. It returns an
// error, fit to show the owner, when the prompt no longer waits or the
// answers don't fit its questions.
type QuestionResponder func(answers []bus.QuestionAnswer, cancel bool) error

// ApprovalPresenter is implemented by channels that show the agent's
// approval requests with Approve and Deny, such as the web chat. Other
// channels get them as the numbered text message.
type ApprovalPresenter interface {
	// ShowApproval shows prompt in chatID, and keeps showing it to clients
	// that join the chat, until ApprovalResolved. respond delivers the
	// owner's answer; only the owner's may be delivered.
	ShowApproval(ctx context.Context, chatID string, prompt bus.ApprovalPrompt, respond ApprovalResponder) error
	// ApprovalResolved tells the chat that the prompt id no longer waits,
	// with a bus.Approval* outcome.
	ApprovalResolved(ctx context.Context, chatID, id, outcome string)
}

// ApprovalResponder delivers the owner's answer to an approval prompt.
type ApprovalResponder func(approve bool) error
