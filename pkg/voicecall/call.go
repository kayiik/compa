package voicecall

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/session"
)

const (
	bridgeIOTimeout    = 5 * time.Second
	toolNoteInterval   = 5 * time.Second
	maxCallTasks       = 1024
	maxCallDelegations = 4096
)

var (
	ErrTaskNotActive = errors.New("voice call: task is not active")
	ErrCallLimit     = errors.New("voice call: task/delegation limit reached")
)

// Options are server-created. The authenticated owner context must not come
// from a talker's delegation arguments. Publish uses the normal inbound bus;
// OnTask enqueues a snapshot for transport and must not re-enter Call.
type Options struct {
	ID          string
	SessionKey  string
	Owner       bus.InboundContext
	Talker      realtime.Session
	Config      *config.Config
	AppendLimit int
	Publish     func(context.Context, bus.InboundMessage) error
	OnTask      func(Task) error
	Now         func() time.Time
}

// Call owns delegated-work state. Its methods serialize state changes and
// bounded side effects. Transcript intake has its own lock so late fragments
// can arrive while Delegate is waiting for them.
type Call struct {
	mu          sync.Mutex
	options     Options
	transcript  *TranscriptBuffer
	tasks       map[string]*taskState
	order       []string
	delegations map[string]struct{}
	published   map[string]publishedInput
	active      string
	lastOffset  int64
	startedAt   time.Time
	activityMu  sync.Mutex
	activityAt  time.Time
	callConfig  config.VoiceCallConfig
	ending      atomic.Bool
	closeDone   chan struct{}
	ended       *Ended
	closeError  error
	usage       float64
	tokens      realtime.TokenUsage
}

func New(options Options) (*Call, error) {
	if !options.Owner.SenderIsOwner || options.Owner.Channel == "" || options.Owner.ChatID == "" || options.Owner.SenderID == "" {
		return nil, errors.New("voice call: authenticated owner context is required")
	}
	if !session.IsOpaqueSessionKey(options.SessionKey) || options.Talker == nil || options.Publish == nil {
		return nil, errors.New("voice call: session, talker and inbound publisher are required")
	}
	if options.ID == "" {
		options.ID = "call-" + rand.Text()
	}
	if len(options.ID) > 200 {
		return nil, errors.New("voice call: call id is too long")
	}
	if options.Config == nil {
		options.Config = &config.Config{}
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.AppendLimit <= 0 {
		options.AppendLimit = 500
	}
	if err := options.Config.Voice.Call.Validate(); err != nil {
		return nil, err
	}
	options.Owner.Raw = maps.Clone(options.Owner.Raw)
	// Carry only selected chat context; never inherit a previous recording,
	// control or prompt-answer marker from an inbound message used as owner.
	raw := make(map[string]string)
	for _, key := range []string{bus.MetadataKeyModelSelection, bus.MetadataKeySelectedModule} {
		if value := options.Owner.Raw[key]; value != "" {
			raw[key] = value
		}
	}
	options.Owner.Raw = raw
	now := options.Now()
	return &Call{options: options, transcript: NewTranscriptBuffer(), tasks: make(map[string]*taskState),
		delegations: make(map[string]struct{}), published: make(map[string]publishedInput),
		startedAt: now, activityAt: now, callConfig: options.Config.Voice.Call, closeDone: make(chan struct{})}, nil
}

func (c *Call) ID() string         { return c.options.ID }
func (c *Call) SessionKey() string { return c.options.SessionKey }
func (c *Call) AddTranscript(fragment realtime.Transcript) error {
	c.activityMu.Lock()
	defer c.activityMu.Unlock()
	if c.ending.Load() {
		return ErrCallEnded
	}
	if err := c.transcript.Add(fragment); err != nil {
		return err
	}
	if fragment.Speaker == realtime.SpeakerUser && strings.TrimSpace(fragment.Text) != "" {
		c.touchActivityLocked()
	}
	return nil
}

func (c *Call) Tasks() []Task {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Task, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.tasks[id].Task)
	}
	return out
}

func (c *Call) Delegate(ctx context.Context, delegation realtime.Delegation) error {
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
	if delegation.ID == "" || len(delegation.ID) > 200 || delegation.OffsetMs < 0 {
		return errors.New("voice call: invalid delegation")
	}
	if _, seen := c.delegations[delegation.ID]; seen {
		return nil
	}
	if len(c.delegations) >= maxCallDelegations {
		return ErrCallLimit
	}
	text, recent := delegation.Text, ""
	if text == "" {
		request, err := c.transcript.Request(ctx, c.lastOffset, delegation.OffsetMs)
		if errors.Is(err, ErrNoFreshSpeech) {
			c.delegations[delegation.ID] = struct{}{}
			return c.replyAndComplete(ctx, delegation.ID, Question, "I did not catch a new request. Please repeat or clarify it.")
		}
		if err != nil {
			return err
		}
		text, recent = request.Text, request.Context
	} else {
		recent = transcriptContext(c.transcript.Fragments(), delegation.OffsetMs)
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxTranscriptFragmentBytes || !utf8.ValidString(text) {
		return errors.New("voice call: empty or oversized request")
	}
	fields := strings.Fields(text)
	if command := strings.ToLower(fields[0]); command == "/approve" || command == "/deny" {
		c.delegations[delegation.ID] = struct{}{}
		return c.replyAndComplete(ctx, delegation.ID, Progress, "Approvals must be approved or denied on screen; speech does not approve a tool.")
	}
	task := c.tasks[c.active]
	if task != nil && !task.terminal() && task.questionID != "" {
		message := c.inbound(text, delegation.ID, task.Revision, recent)
		message.Context.Raw[bus.MetadataKeyCallQuestionID] = task.questionID
		if err := c.options.Publish(ctx, bus.NormalizeInboundMessage(message)); err != nil {
			return err
		}
		c.delegations[delegation.ID] = struct{}{}
		previous := task.DelegationID
		task.DelegationID = delegation.ID
		c.lastOffset = max(c.lastOffset, delegation.OffsetMs)
		c.touchActivity()
		if err := c.completeDelegation(ctx, previous); err != nil {
			return err
		}
		return c.emitTask(task)
	}
	if task != nil && !task.terminal() && task.StopRequested {
		c.delegations[delegation.ID] = struct{}{}
		return c.replyAndComplete(ctx, delegation.ID, Progress, "Waiting for the task to confirm it stopped. Please repeat a new request afterwards.")
	}
	newTask := task == nil || task.terminal()
	if newTask {
		if len(c.tasks) >= maxCallTasks {
			return ErrCallLimit
		}
		task = &taskState{Task: Task{ID: delegation.ID, Revision: 0, Status: TaskRunning}, approvals: make(map[string]struct{})}
	}
	revision := task.Revision + 1
	previous := task.DelegationID
	message := c.inbound(text, delegation.ID, revision, recent)
	if err := c.options.Publish(ctx, message); err != nil {
		return err
	}
	if newTask {
		c.tasks[task.ID] = task
		c.order = append(c.order, task.ID)
		c.active = task.ID
	}
	task.Revision, task.Request, task.DelegationID, task.messageID = revision, text, delegation.ID, message.MessageID
	task.pendingTool = ""
	if !newTask && len(task.approvals) == 0 {
		task.Status = TaskSteered
	}
	c.published[message.MessageID] = publishedInput{taskID: task.ID, revision: revision, request: text}
	c.delegations[delegation.ID] = struct{}{}
	c.lastOffset = max(c.lastOffset, delegation.OffsetMs)
	c.touchActivity()
	if previous != "" && previous != delegation.ID {
		if err := c.completeDelegation(ctx, previous); err != nil {
			return err
		}
	}
	if err := c.emitTask(task); err != nil {
		return err
	}
	if len(task.approvals) > 0 {
		return c.note(ctx, task, "Approvals are given on screen; voice updates do not approve them.")
	}
	return nil
}

func (c *Call) StopTask(ctx context.Context, taskID string) error {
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
	task := c.tasks[taskID]
	if task == nil || taskID != c.active || task.terminal() {
		return ErrTaskNotActive
	}
	if task.StopRequested {
		return nil
	}
	message := c.inbound("/stop", task.DelegationID, task.Revision, "")
	message.Context.Raw[bus.MetadataKeyCallControl] = bus.CallControlStop
	if err := c.options.Publish(ctx, message); err != nil {
		return err
	}
	task.StopRequested = true
	task.pendingTool = ""
	return c.emitTask(task) // no spoken confirmation until an aborted terminal event
}

func (c *Call) inbound(text, delegationID string, revision int, recent string) bus.InboundMessage {
	inbound := c.options.Owner
	inbound.Raw = maps.Clone(inbound.Raw)
	if inbound.Raw == nil {
		inbound.Raw = make(map[string]string)
	}
	delete(inbound.Raw, bus.MetadataKeyCallControl)
	delete(inbound.Raw, bus.MetadataKeyCallQuestionID)
	inbound.MessageID = "call-input-" + rand.Text()
	inbound.Raw[bus.MetadataKeyOrigin], inbound.Raw[bus.MetadataKeyCallID] = bus.OriginCall, c.ID()
	inbound.Raw[bus.MetadataKeyDelegationID], inbound.Raw[bus.MetadataKeyCallRevision] = delegationID, strconv.Itoa(revision)
	inbound.Raw[bus.MetadataKeyCallTranscript] = recent
	return bus.NormalizeInboundMessage(bus.InboundMessage{Context: inbound, SessionKey: c.options.SessionKey, Content: text})
}

func (c *Call) emitTask(task *taskState) error {
	c.touchActivity()
	if c.options.OnTask != nil {
		return c.options.OnTask(task.Task)
	}
	return nil
}

func (c *Call) note(ctx context.Context, task *taskState, text string) error {
	return c.options.Talker.Note(ctx, task.DelegationID, AppendContent(c.options.Config, Progress, text, c.options.AppendLimit))
}

func (c *Call) commentary(ctx context.Context, delegationID string, kind ContentKind, text string) error {
	return c.options.Talker.Commentary(ctx, delegationID, AppendContent(c.options.Config, kind, text, c.options.AppendLimit))
}

func (c *Call) completeDelegation(ctx context.Context, id string) error {
	if completer, ok := c.options.Talker.(realtime.DelegationCompleter); ok && id != "" {
		return completer.CompleteDelegation(ctx, id)
	}
	return nil
}

func (c *Call) finalCommentary(ctx context.Context, id, text string) error {
	return c.replyAndComplete(ctx, id, Result, text)
}

func (c *Call) replyAndComplete(ctx context.Context, id string, kind ContentKind, text string) error {
	if err := c.commentary(ctx, id, kind, text); err != nil {
		return err
	}
	return c.completeDelegation(ctx, id)
}

func (c *Call) shortRequest(text string) string {
	text = c.options.Config.SensitiveDataReplacer().Replace(text)
	words := strings.Fields(text)
	if len(words) > 15 {
		words = words[:15]
	}
	return strings.Join(words, " ")
}

func questionText(questions []bus.Question) string {
	var text strings.Builder
	for i, question := range questions {
		fmt.Fprintf(&text, "%d. %s\n", i+1, question.Question)
		for j, option := range question.Options {
			fmt.Fprintf(&text, "%d. %s\n", j+1, option.Label)
		}
	}
	return text.String()
}

func (c *Call) announceQuestion(ctx context.Context, task *taskState, questions []bus.Question) error {
	const prefix = "Question: "
	limit := min(maxSpokenTokens, c.options.AppendLimit) - len(prefix)
	if limit < 4 {
		return errors.New("voice call: append limit cannot carry a question")
	}
	// This is authored speech layout, not markdown: list stripping must not
	// remove the numbers the answer parser expects. Redact before splitting
	// so no portion of a known secret can escape across append boundaries.
	text := c.options.Config.SensitiveDataReplacer().Replace(questionText(questions))
	for strings.TrimSpace(text) != "" {
		text = strings.TrimLeft(text, " \r\n\t")
		chunk := utf8Prefix(text, limit)
		if len(chunk) < len(text) {
			boundary := strings.LastIndex(chunk, "\n")
			if boundary <= 0 {
				boundary = strings.LastIndexAny(chunk, " \t")
			}
			if boundary > 0 {
				chunk = chunk[:boundary]
			}
		}
		if chunk == "" {
			return errors.New("voice call: question fragment does not fit append")
		}
		if err := c.options.Talker.Commentary(ctx, task.DelegationID, prefix+strings.TrimSpace(chunk)); err != nil {
			return err
		}
		text = text[len(chunk):]
	}
	return nil
}
