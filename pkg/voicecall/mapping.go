package voicecall

import (
	"context"
	"slices"
	"strings"

	"github.com/kayiik/compa/pkg/bus"
	runtimeevents "github.com/kayiik/compa/pkg/events"
)

// ReasonerEvent is normalized at the gateway boundary. This package never
// imports agent payload types or tool arguments/credentials.
type ReasonerEvent struct {
	Kind                         runtimeevents.Kind
	SessionKey, TurnID           string
	MessageIDs                   []string
	Tool, Status, Content, Error string
	PromptID, Outcome            string
	Questions                    []bus.Question
}

func (c *Call) Observe(ctx context.Context, event ReasonerEvent) error {
	if event.SessionKey != c.options.SessionKey || event.TurnID == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, bridgeIOTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.ending.Load() {
		return ErrCallEnded
	}
	task := c.tasks[c.active]
	if task == nil || task.terminal() {
		return nil
	}
	if event.Kind == runtimeevents.KindAgentTurnStart || event.Kind == runtimeevents.KindAgentSteeringInjected {
		matched := c.matchInput(task, event.MessageIDs)
		if matched.revision == 0 {
			return nil
		}
		if task.TurnID != event.TurnID {
			if matched.revision != task.Revision && task.TurnID != "" {
				return nil
			}
			task.TurnID, task.appliedRevision = event.TurnID, 0
		}
		task.appliedRevision = max(task.appliedRevision, matched.revision)
		if matched.revision != task.Revision {
			return nil
		}
		if task.questionID == "" && len(task.approvals) == 0 {
			if event.Kind == runtimeevents.KindAgentTurnStart {
				task.Status = TaskRunning
			} else {
				task.Status = TaskSteered
			}
		}
		if err := c.emitTask(task); err != nil {
			return err
		}
		if event.Kind == runtimeevents.KindAgentTurnStart {
			return c.note(ctx, task, "Working on: "+c.shortRequest(matched.request))
		}
		return c.note(ctx, task, "The request changed: "+c.shortRequest(matched.request))
	}
	if event.Kind == runtimeevents.KindAgentTurnEnd {
		latest := slices.Contains(event.MessageIDs, task.messageID)
		if latest && task.TurnID != "" && task.TurnID != event.TurnID && task.appliedRevision == task.Revision {
			return nil
		}
		confirmedStop := task.StopRequested && event.Status == "aborted" && task.TurnID == event.TurnID
		if !latest && !confirmedStop {
			// The old turn ended before it consumed the correction. A later
			// continuation can still take it; never attach the old result.
			if task.TurnID == event.TurnID && task.appliedRevision < task.Revision {
				task.TurnID, task.appliedRevision = "", 0
			}
			return nil
		}
		task.TurnID = event.TurnID
		switch event.Status {
		case "completed":
			task.Status = TaskDone
		case "aborted":
			task.Status = TaskStopped
		case "error":
			task.Status = TaskFailed
		default:
			return nil
		}
		task.pendingTool, task.questionID = "", ""
		if err := c.emitTask(task); err != nil {
			return err
		}
		switch task.Status {
		case TaskStopped:
			return c.finalCommentary(ctx, task.DelegationID, "Stopped.")
		case TaskFailed:
			return c.finalCommentary(ctx, task.DelegationID, failureSentence(c.options.Config.SensitiveDataReplacer().Replace(event.Error)))
		default:
			text := event.Content
			if strings.TrimSpace(text) == "" {
				text = "The task finished without a spoken result. Check the chat."
			}
			return c.finalCommentary(ctx, task.DelegationID, text)
		}
	}
	if task.TurnID != event.TurnID {
		return nil
	}
	c.touchActivity()
	switch event.Kind {
	case runtimeevents.KindAgentToolExecStart:
		if task.StopRequested || task.appliedRevision != task.Revision || strings.TrimSpace(event.Tool) == "" {
			return nil
		}
		task.pendingTool = event.Tool
		return c.flushTool(ctx, task)
	case runtimeevents.KindApprovalRequested:
		if event.PromptID == "" {
			return nil
		}
		if _, exists := task.approvals[event.PromptID]; exists {
			return nil
		}
		task.approvals[event.PromptID] = struct{}{}
		task.Status = TaskWaitingApproval
		if err := c.emitTask(task); err != nil {
			return err
		}
		return c.commentary(ctx, task.DelegationID, Progress, "I need your approval on screen to use "+event.Tool+". Please approve or deny on the card.")
	case runtimeevents.KindApprovalResolved:
		if _, exists := task.approvals[event.PromptID]; !exists {
			return nil
		}
		delete(task.approvals, event.PromptID)
		c.resumeTask(task)
		if err := c.emitTask(task); err != nil {
			return err
		}
		return c.note(ctx, task, "Approval outcome: "+event.Outcome)
	case runtimeevents.KindQuestionRequested:
		if event.PromptID == "" || len(event.Questions) == 0 || event.PromptID == task.questionID {
			return nil
		}
		task.questionID = event.PromptID
		task.Status = TaskWaitingAnswer
		if err := c.emitTask(task); err != nil {
			return err
		}
		return c.announceQuestion(ctx, task, event.Questions)
	case runtimeevents.KindQuestionResolved:
		if task.questionID != event.PromptID || task.questionID == "" {
			return nil
		}
		task.questionID = ""
		c.resumeTask(task)
		if err := c.emitTask(task); err != nil {
			return err
		}
		return c.note(ctx, task, "Question outcome: "+event.Outcome)
	case runtimeevents.KindAgentError:
		if task.appliedRevision != task.Revision {
			return nil
		}
		return c.note(ctx, task, "An error was reported; waiting for the task's final outcome.")
	}
	return nil
}

func (c *Call) matchInput(task *taskState, ids []string) publishedInput {
	var matched publishedInput
	for _, id := range ids {
		input := c.published[id]
		if input.taskID == task.ID && input.revision > matched.revision {
			matched = input
		}
	}
	return matched
}

func (c *Call) resumeTask(task *taskState) {
	switch {
	case len(task.approvals) > 0:
		task.Status = TaskWaitingApproval
	case task.questionID != "":
		task.Status = TaskWaitingAnswer
	default:
		task.Status = TaskRunning
	}
}

// FlushProgress coalesces tool starts even when no further runtime event
// arrives. The transport/lifecycle runner calls this on its bounded tick.
func (c *Call) FlushProgress(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, bridgeIOTimeout)
	defer cancel()
	if c.ending.Load() {
		return ErrCallEnded
	}
	task := c.tasks[c.active]
	if task == nil || task.terminal() || task.StopRequested || task.appliedRevision != task.Revision {
		return nil
	}
	return c.flushTool(ctx, task)
}

func (c *Call) flushTool(ctx context.Context, task *taskState) error {
	if task.pendingTool == "" || task.toolNoted && c.options.Now().Sub(task.lastToolNote) < toolNoteInterval {
		return nil
	}
	if err := c.note(ctx, task, "Using "+task.pendingTool); err != nil {
		return err
	}
	task.pendingTool = ""
	task.lastToolNote, task.toolNoted = c.options.Now(), true
	return nil
}

func failureSentence(reason string) string {
	reason = strings.TrimSpace(strings.SplitN(reason, "\n", 2)[0])
	if reason == "" {
		return "That task did not work. Details are on screen."
	}
	if end := strings.IndexAny(reason, ".!?"); end >= 0 {
		reason = reason[:end]
	}
	return "That did not work: " + strings.TrimSpace(reason) + "."
}
