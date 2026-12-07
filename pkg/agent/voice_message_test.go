package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/audio/asr"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/media"
	"github.com/kayiik/compa/pkg/session/history"
)

type voiceMessageTranscriber struct {
	text  string
	err   error
	calls int
}

func (*voiceMessageTranscriber) Name() string { return "voice-message-test" }
func (s *voiceMessageTranscriber) Transcribe(context.Context, string) (*asr.TranscriptionResponse, error) {
	s.calls++
	return &asr.TranscriptionResponse{Text: s.text}, s.err
}

type voiceMessageChannel struct {
	fakeChannel
	results chan bus.VoiceTranscript
	err     error
}

func (c *voiceMessageChannel) VoiceTranscribed(_ context.Context, _ string, r bus.VoiceTranscript) error {
	c.results <- r
	return c.err
}

func recordedVoiceForTest(t *testing.T, al *AgentLoop, msgBus *bus.MessageBus) (bus.InboundMessage, *voiceMessageChannel) {
	t.Helper()
	store := media.NewFileMediaStore()
	path := filepath.Join(t.TempDir(), "voice.wav")
	if err := os.WriteFile(path, []byte("fake audio for the fake transcriber"), 0o600); err != nil {
		t.Fatal(err)
	}
	ref, err := store.Store(path, media.MediaMeta{ContentType: "audio/wav", CleanupPolicy: media.CleanupPolicyForgetOnly}, "scope")
	if err != nil {
		t.Fatal(err)
	}
	al.SetMediaStore(store)
	ch := &voiceMessageChannel{results: make(chan bus.VoiceTranscript, 4)}
	al.SetChannelManager(newStartedTestChannelManager(t, msgBus, store, "web", ch))
	return bus.InboundMessage{
		Context: bus.InboundContext{Channel: "web", ChatID: "web:voice-session", SenderID: "owner", SenderIsOwner: true,
			ChatType: "direct", MessageID: "client-voice-1", Raw: map[string]string{
				bus.MetadataKeyVoiceID: "recording-1", bus.MetadataKeyVoiceURL: "/web/media/recording-1",
				bus.MetadataKeyVoiceMediaRef: ref, bus.MetadataKeyVoiceDuration: "1000",
			}},
		Content: "[voice]", Media: []string{ref},
	}, ch
}

func TestRecordedVoiceTranscribesOnceAndPersistsItsPlayableHistory(t *testing.T) {
	t.Setenv("COMPA_HOME", t.TempDir())
	provider := &recordingProvider{}
	al, msgBus := newDispatchTestLoop(t, provider)
	transcriber := &voiceMessageTranscriber{text: "bring two pieces of bread"}
	al.SetTranscriber(transcriber)
	msg, ch := recordedVoiceForTest(t, al, msgBus)
	prepared := al.prepareInboundMessageForAgent(context.Background(), msg)
	if prepared.Content != "[voice: bring two pieces of bread]" || len(prepared.Media) != 0 {
		t.Fatalf("prepared voice = %+v", prepared)
	}
	if _, err := al.processMessage(context.Background(), prepared); err != nil {
		t.Fatal(err)
	}
	if transcriber.calls != 1 {
		t.Fatalf("transcriptions = %d, want one despite preparing twice", transcriber.calls)
	}
	result := <-ch.results
	if result.MessageID != "client-voice-1" || result.Text != transcriber.text || result.Error != "" {
		t.Fatalf("live transcript = %+v", result)
	}
	found := false
	for _, m := range provider.lastMessages {
		if m.Role == "user" && strings.Contains(m.Content, "[voice: bring two pieces of bread]") {
			found = true
			if len(m.Media) != 0 {
				t.Fatal("reasoner received the raw recording as well as the transcript")
			}
		}
	}
	if !found {
		t.Fatalf("reasoner did not receive the transcript: %+v", provider.lastMessages)
	}
	reader := history.Reader{Dir: filepath.Join(al.GetRegistry().GetDefaultAgent().Workspace, "sessions")}
	detail, err := reader.Get("voice-session")
	if err != nil || len(detail.Messages) < 1 {
		t.Fatalf("reopened history = %+v, %v", detail, err)
	}
	voice := detail.Messages[0].Voice
	if voice == nil || voice.MessageID != "client-voice-1" || voice.URL != "/web/media/recording-1" ||
		voice.Transcript != transcriber.text || voice.DurationMS != 1000 {
		t.Fatalf("persisted voice = %+v", voice)
	}
}

func TestRecordedVoiceFailureOrSilenceDoesNotStartAReasonerTurn(t *testing.T) {
	for _, mode := range []string{"failed", "no_speech", "non_speech", "unconfigured"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMPA_HOME", t.TempDir())
			provider := &recordingProvider{}
			al, msgBus := newDispatchTestLoop(t, provider)
			if mode != "unconfigured" {
				transcriber := &voiceMessageTranscriber{text: " \n "}
				if mode == "failed" {
					transcriber.err = errors.New("private provider diagnostic")
				}
				if mode == "non_speech" {
					transcriber.text = "[Music] [Applause]"
				}
				al.SetTranscriber(transcriber)
			}
			msg, ch := recordedVoiceForTest(t, al, msgBus)
			prepared := al.prepareInboundMessageForAgent(context.Background(), msg)
			if reply, err := al.processMessage(context.Background(), prepared); err != nil || reply != "" {
				t.Fatalf("a failed recording started a reply: %q, %v", reply, err)
			}
			if provider.lastMessages != nil {
				t.Fatal("a failed recording called the reasoner")
			}
			result := <-ch.results
			want := mode
			if mode == "unconfigured" {
				want = "failed"
			}
			if mode == "non_speech" {
				want = "no_speech"
			}
			if result.Error != want || result.Text != "" || len(ch.results) != 0 {
				t.Fatalf("one correlated safe failure expected, got %+v", result)
			}
			reader := history.Reader{Dir: filepath.Join(al.GetRegistry().GetDefaultAgent().Workspace, "sessions")}
			detail, err := reader.Get("voice-session")
			if err != nil || len(detail.Messages) != 1 || detail.Messages[0].Voice == nil || detail.Messages[0].Voice.Error != want {
				t.Fatalf("failed recording missing or duplicated in history: %+v, %v", detail, err)
			}
		})
	}
}

func TestRecordedVoiceFailureDoesNotSteerAnActiveTurn(t *testing.T) {
	t.Setenv("COMPA_HOME", t.TempDir())
	al, msgBus := newDispatchTestLoop(t, &recordingProvider{})
	al.SetTranscriber(&voiceMessageTranscriber{})
	msg, _ := recordedVoiceForTest(t, al, msgBus)
	sessionKey, _, ok := al.resolveSteeringTarget(msg)
	if !ok {
		t.Fatal("voice message was not routable")
	}
	al.activeTurnStates.Store(sessionKey, &turnState{turnID: "active", phase: TurnPhaseTools})
	defer al.activeTurnStates.Delete(sessionKey)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	al.dispatchInbound(ctx, msg)
	for al.intake.busy(sessionKey) {
		select {
		case <-ctx.Done():
			t.Fatal("voice intake did not finish")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if got := al.pendingSteeringCountForScope(sessionKey); got != 0 {
		t.Fatalf("failed voice message steered the active turn (%d queued)", got)
	}
}

func TestDeletedRecordingDoesNotRecreateHistoryAfterTranscription(t *testing.T) {
	t.Setenv("COMPA_HOME", t.TempDir())
	provider := &recordingProvider{}
	al, msgBus := newDispatchTestLoop(t, provider)
	al.SetTranscriber(&voiceMessageTranscriber{text: "late transcript"})
	msg, channel := recordedVoiceForTest(t, al, msgBus)
	channel.err = os.ErrNotExist
	if reply, err := al.processMessage(context.Background(), msg); err != nil || reply != "" {
		t.Fatalf("deleted voice message started a reply: %q, %v", reply, err)
	}
	if provider.lastMessages != nil {
		t.Fatal("deleted recording called the reasoner")
	}
	reader := history.Reader{Dir: filepath.Join(al.GetRegistry().GetDefaultAgent().Workspace, "sessions")}
	if _, err := reader.Get("voice-session"); !errors.Is(err, history.ErrNotFound) {
		t.Fatalf("deleted recording recreated its session: %v", err)
	}
}

type canceledVoiceTranscriber struct{ started, stopped chan struct{} }

func (*canceledVoiceTranscriber) Name() string { return "cancel-test" }
func (s *canceledVoiceTranscriber) Transcribe(ctx context.Context, _ string) (*asr.TranscriptionResponse, error) {
	close(s.started)
	<-ctx.Done()
	close(s.stopped)
	return nil, ctx.Err()
}

func TestStopCancelsVoiceTranscriptionAndKeepsANewMessage(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprint("busy=", busy), func(t *testing.T) {
			t.Setenv("COMPA_HOME", t.TempDir())
			started, release := make(chan struct{}), make(chan struct{})
			provider := &blockingDirectProvider{firstStarted: started, releaseFirst: release, firstResp: "fresh reply", finalResp: "fresh reply"}
			if !busy {
				close(release)
			}
			al, msgBus := newDispatchTestLoop(t, provider)
			transcriber := &canceledVoiceTranscriber{started: make(chan struct{}), stopped: make(chan struct{})}
			al.SetTranscriber(transcriber)
			voice, _ := recordedVoiceForTest(t, al, msgBus)
			voice = bus.NormalizeInboundMessage(voice)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			plain := func(id, text string) bus.InboundMessage {
				msg := voice
				msg.Context = voice.Context
				msg.Context.Raw = nil
				msg.Context.MessageID, msg.MessageID, msg.Content, msg.Media = id, id, text, nil
				return msg
			}
			if busy {
				al.dispatchInbound(ctx, plain("initial", "begin"))
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal("initial turn did not start")
				}
			}
			al.dispatchInbound(ctx, voice)
			select {
			case <-transcriber.started:
			case <-ctx.Done():
				t.Fatal("transcription did not start")
			}
			al.dispatchInbound(ctx, plain("stop", "/stop"))
			select {
			case <-transcriber.stopped:
			case <-ctx.Done():
				t.Fatal("/stop waited behind or failed to cancel STT")
			}
			al.dispatchInbound(ctx, plain("new", "fresh typed message"))
			wantCalls := 1
			if busy {
				wantCalls = 2
			}
			key, _, _ := al.resolveSteeringTarget(voice)
			for {
				provider.mu.Lock()
				calls := provider.calls
				provider.mu.Unlock()
				if calls == wantCalls && al.getActiveTurnState(key) == nil && !al.intake.busy(key) && len(al.workerSem) == 0 {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatalf("new message lost or canceled voice started work: calls=%d, want %d", calls, wantCalls)
				case <-time.After(10 * time.Millisecond):
				}
			}
		})
	}
}

func TestPreparedIntakeKeepsItsContextUntilTheNewWorkerFinishes(t *testing.T) {
	t.Setenv("COMPA_HOME", t.TempDir())
	started, release := make(chan struct{}), make(chan struct{})
	provider := &blockingDirectProvider{firstStarted: started, releaseFirst: release, firstResp: "first", finalResp: "voice reply"}
	al, msgBus := newDispatchTestLoop(t, provider)
	transcriber := &blockingTranscriber{started: make(chan struct{}, 1), release: make(chan struct{})}
	al.SetTranscriber(transcriber)
	voice, _ := recordedVoiceForTest(t, al, msgBus)
	voice = bus.NormalizeInboundMessage(voice)
	initial := voice
	initial.Context = voice.Context
	initial.Context.Raw = nil
	initial.Content, initial.Media, initial.MessageID, initial.Context.MessageID = "begin", nil, "initial", "initial"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	al.dispatchInbound(ctx, initial)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("initial turn did not start")
	}
	al.dispatchInbound(ctx, voice)
	select {
	case <-transcriber.started:
	case <-ctx.Done():
		t.Fatal("intake did not start")
	}
	close(release)
	key, _, _ := al.resolveSteeringTarget(voice)
	for al.getActiveTurnState(key) != nil || len(al.workerSem) != 0 {
		select {
		case <-ctx.Done():
			t.Fatal("initial turn did not finish")
		case <-time.After(10 * time.Millisecond):
		}
	}
	close(transcriber.release)
	for {
		provider.mu.Lock()
		calls := provider.calls
		provider.mu.Unlock()
		if calls == 2 && al.getActiveTurnState(key) == nil && !al.intake.busy(key) && len(al.workerSem) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("intake canceled the new worker's context")
		case <-time.After(10 * time.Millisecond):
		}
	}
	history := al.GetRegistry().GetDefaultAgent().Sessions.GetHistory(key)
	if len(history) == 0 || history[len(history)-1].Content != "voice reply" {
		t.Fatalf("prepared voice turn did not finish: %+v", history)
	}
}
