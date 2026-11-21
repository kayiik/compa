package gateway

import (
	"slices"

	"github.com/kayiik/compa/pkg/agent"
	runtimeevents "github.com/kayiik/compa/pkg/events"
	"github.com/kayiik/compa/pkg/voicecall"
)

// voiceCallEvent is the typed boundary between agent runtime payloads and the
// call bridge. Tool arguments and arbitrary event attributes are not copied.
func voiceCallEvent(event runtimeevents.Event) (voicecall.ReasonerEvent, bool) {
	if event.Source.Component != "agent" || event.Scope.SessionKey == "" || event.Scope.TurnID == "" || event.Correlation.ParentTurnID != "" {
		return voicecall.ReasonerEvent{}, false
	}
	result := voicecall.ReasonerEvent{Kind: event.Kind, SessionKey: event.Scope.SessionKey, TurnID: event.Scope.TurnID}
	switch event.Kind {
	case runtimeevents.KindAgentInputCancelled:
		payload, ok := event.Payload.(agent.InputCancelledPayload)
		if !ok {
			return result, false
		}
		result.Kind = runtimeevents.KindAgentTurnEnd
		result.Status, result.MessageIDs = "aborted", slices.Clone(payload.MessageIDs)
	case runtimeevents.KindAgentTurnStart:
		payload, ok := event.Payload.(agent.TurnStartPayload)
		if !ok {
			return result, false
		}
		result.MessageIDs = slices.Clone(payload.MessageIDs)
	case runtimeevents.KindAgentSteeringInjected:
		payload, ok := event.Payload.(agent.SteeringInjectedPayload)
		if !ok {
			return result, false
		}
		result.MessageIDs = slices.Clone(payload.MessageIDs)
	case runtimeevents.KindAgentTurnEnd:
		payload, ok := event.Payload.(agent.TurnEndPayload)
		if !ok {
			return result, false
		}
		if payload.Status != agent.TurnEndStatusCompleted && payload.Status != agent.TurnEndStatusAborted && payload.Status != agent.TurnEndStatusError {
			return result, false
		}
		result.MessageIDs = slices.Clone(payload.MessageIDs)
		result.Status, result.Content, result.Error = string(payload.Status), payload.FinalContent, payload.Error
	case runtimeevents.KindAgentToolExecStart:
		payload, ok := event.Payload.(agent.ToolExecStartPayload)
		if !ok {
			return result, false
		}
		result.Tool = payload.Tool
	case runtimeevents.KindApprovalRequested:
		payload, ok := event.Payload.(agent.ApprovalRequestedPayload)
		if !ok {
			return result, false
		}
		result.PromptID, result.Tool = payload.ApprovalID, payload.Tool
	case runtimeevents.KindApprovalResolved:
		payload, ok := event.Payload.(agent.ApprovalResolvedPayload)
		if !ok {
			return result, false
		}
		result.PromptID, result.Outcome = payload.ApprovalID, payload.Resolution
	case runtimeevents.KindQuestionWaiting:
		payload, ok := event.Payload.(agent.QuestionRequestedPayload)
		if !ok {
			return result, false
		}
		result.PromptID = payload.QuestionID
		result.Kind = runtimeevents.KindQuestionRequested
		result.Questions = slices.Clone(payload.Questions)
		for i := range result.Questions {
			result.Questions[i].Options = slices.Clone(payload.Questions[i].Options)
		}
	case runtimeevents.KindQuestionResolved:
		payload, ok := event.Payload.(agent.QuestionResolvedPayload)
		if !ok {
			return result, false
		}
		result.PromptID, result.Outcome = payload.QuestionID, payload.Outcome
	case runtimeevents.KindAgentError:
		if _, ok := event.Payload.(agent.ErrorPayload); !ok {
			return result, false
		}
	default:
		return result, false
	}
	return result, true
}
