package web

import (
	"strings"
	"time"
)

// Protocol message types.
const (
	// TypeMessageSend is sent from client to server.
	TypeMessageSend = "message.send"
	TypeMediaSend   = "media.send"
	TypePing        = "ping"
	// TypeQuestionAnswer answers, and TypeQuestionCancel cancels, a question
	// the agent asked with question.create.
	TypeQuestionAnswer = "question.answer"
	TypeQuestionCancel = "question.cancel"
	// TypeApprovalAnswer answers an approval the agent asked with
	// approval.create.
	TypeApprovalAnswer = "approval.answer"

	// TypeMessageCreate is sent from server to client.
	TypeMessageCreate = "message.create"
	TypeMessageUpdate = "message.update"
	TypeMessageDelete = "message.delete"
	// TypeMessageTranscript updates the owner's recorded message.
	TypeMessageTranscript = "message.transcript"
	TypeMediaCreate       = "media.create"
	TypeTypingStart       = "typing.start"
	TypeTypingStop        = "typing.stop"
	// TypeTurnStart and TypeTurnEnd frame each turn that answers the
	// session's messages; turn.end comes after every frame of the reply.
	TypeTurnStart = "turn.start"
	TypeTurnEnd   = "turn.end"
	// TypeQuestionCreate shows a question with choices; TypeQuestionResolved
	// says it no longer waits.
	TypeQuestionCreate   = "question.create"
	TypeQuestionResolved = "question.resolved"
	// TypeApprovalCreate shows an approval with Approve and Deny;
	// TypeApprovalResolved says it no longer waits.
	TypeApprovalCreate   = "approval.create"
	TypeApprovalResolved = "approval.resolved"
	TypeError            = "error"
	TypePong             = "pong"

	PayloadKeyContent        = "content"
	PayloadKeyKind           = "kind"
	PayloadKeyPlaceholder    = "placeholder"
	PayloadKeyToolCalls      = "tool_calls"
	PayloadKeyModelName      = "model_name"
	PayloadKeySelection      = "selection"
	PayloadKeyServedTarget   = "served_target"
	PayloadKeyServedIdentity = "served_identity"
	PayloadKeyUsage          = "usage"
	// PayloadKeyRequestID is the id of the message.send frame a frame
	// answers; PayloadKeyRequestIDs lists every one a turn answers, in order.
	PayloadKeyRequestID  = "request_id"
	PayloadKeyRequestIDs = "request_ids"
	// PayloadKeyStatus is how a turn ended: completed, error or aborted;
	// PayloadKeyError says why a turn that ended with error failed.
	PayloadKeyStatus = "status"
	PayloadKeyError  = "error"

	// Question frames: the question's id, its questions, when it stops
	// waiting (Unix milliseconds), how it ended, and the owner's answers.
	PayloadKeyQuestionID = "question_id"
	PayloadKeyQuestions  = "questions"
	PayloadKeyExpiresAt  = "expires_at"
	PayloadKeyOutcome    = "outcome"
	PayloadKeyAnswers    = "answers"

	// Approval frames: the approval's id, tool, summary, redacted arguments,
	// when it stops waiting (Unix milliseconds), how it ended, and the
	// owner's answer.
	PayloadKeyApprovalID = "approval_id"
	PayloadKeyTool       = "tool"
	PayloadKeySummary    = "summary"
	PayloadKeyArguments  = "arguments"
	PayloadKeyApprove    = "approve"

	MessageKindThought   = "thought"
	MessageKindToolCalls = "tool_calls"
)

// WebMessage is the wire format for all web chat protocol messages.
type WebMessage struct {
	Type      string         `json:"type"`
	ID        string         `json:"id,omitempty"`
	SessionID string         `json:"session_id,omitempty"`
	Timestamp int64          `json:"timestamp,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
}

// newMessage creates a WebMessage with the given type and payload.
func newMessage(msgType string, payload map[string]any) WebMessage {
	return WebMessage{
		Type:      msgType,
		Timestamp: time.Now().UnixMilli(),
		Payload:   payload,
	}
}

func isThoughtPayload(payload map[string]any) bool {
	kind, _ := payload[PayloadKeyKind].(string)
	return strings.EqualFold(strings.TrimSpace(kind), MessageKindThought)
}

func newErrorWithPayload(code, message string, extra map[string]any) WebMessage {
	payload := map[string]any{
		"code":    code,
		"message": message,
	}
	for key, value := range extra {
		payload[key] = value
	}
	return newMessage(TypeError, payload)
}

// newError creates an error WebMessage.
func newError(code, message string) WebMessage {
	return newErrorWithPayload(code, message, nil)
}
