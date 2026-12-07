package voicecall

import "time"

type TaskStatus string

const (
	TaskRunning         TaskStatus = "running"
	TaskSteered         TaskStatus = "steered"
	TaskWaitingApproval TaskStatus = "waiting_approval"
	TaskWaitingAnswer   TaskStatus = "waiting_answer"
	TaskDone            TaskStatus = "done"
	TaskFailed          TaskStatus = "failed"
	TaskStopped         TaskStatus = "stopped"
)

type Task struct {
	ID            string     `json:"task_id"`
	DelegationID  string     `json:"delegation_id"`
	Request       string     `json:"request"`
	Revision      int        `json:"revision"`
	TurnID        string     `json:"turn_id,omitempty"`
	Status        TaskStatus `json:"status"`
	StopRequested bool       `json:"stop_requested,omitempty"`
}

func (t Task) terminal() bool {
	return t.Status == TaskDone || t.Status == TaskFailed || t.Status == TaskStopped
}

type taskState struct {
	Task
	messageID       string
	appliedRevision int
	approvals       map[string]struct{}
	questionID      string
	lastToolNote    time.Time
	toolNoted       bool
	pendingTool     string
}

type publishedInput struct {
	taskID   string
	revision int
	request  string
}
