package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels/web"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/fake"
	"github.com/kayiik/compa/pkg/session"
	"github.com/kayiik/compa/pkg/voicecall"
)

type driverFeed struct{}

func (driverFeed) Close() error  { return nil }
func (driverFeed) Healthy() bool { return true }

func TestDriverRunsAgainstGatewayCallProtocolWithFakeTalker(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	t.Setenv("COMPA_CALLTEST_TOKEN", "test-token")
	cfg := config.DefaultConfig()
	cfg.Voice.Call.Target = "fake/gpt-live-1"
	messageBus := bus.NewMessageBus()
	defer messageBus.Close()
	settings := &config.WebChatSettings{}
	settings.SetToken("test-token")
	channel, err := web.NewWebChannel(&config.Channel{Type: "web", Enabled: true}, settings, messageBus)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := channel.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer channel.Stop(context.Background())
	talker := fake.New(realtime.Audio{PCM: make([]byte, 1920)}, realtime.Transcript{Speaker: realtime.SpeakerAssistant, Text: "Hello", StartMs: 0, EndMs: 40})
	service, err := voicecall.NewService(voicecall.ServiceOptions{
		Config: func() (*config.Config, error) { return cfg, nil },
		Resolve: func(bus.InboundContext) (voicecall.SessionSeed, error) {
			return voicecall.SessionSeed{SessionKey: session.BuildOpaqueSessionKey("calltest")}, nil
		},
		Target: func(context.Context, *config.Config) (voicecall.TalkerTarget, error) {
			return voicecall.TalkerTarget{Talker: talker, Config: realtime.Config{Model: "fake"}}, nil
		},
		Publish: func(context.Context, bus.InboundMessage) error { return nil },
		Subscribe: func(context.Context, string, func(voicecall.ReasonerEvent) error) (voicecall.RuntimeFeed, error) {
			return driverFeed{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	channel.SetCallService(service)
	server := httptest.NewServer(channel)
	defer server.Close()
	root := t.TempDir()
	path := filepath.Join(root, "owner.wav")
	if err := os.WriteFile(path, append(wavHeader(1920), make([]byte, 1920)...), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	outDir := filepath.Join(root, "result")
	err = run(ctx, []string{"-url", "ws" + strings.TrimPrefix(server.URL, "http") + "/web/call?session_id=driver", "-wav", path, "-out", outDir, "-settle", "20ms", "-timeout", "3s"}, &output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "elapsed_ms") || !strings.Contains(output.String(), "call.ended") {
		t.Fatalf("timing table missing: %s", output.String())
	}
	data, err := os.ReadFile(filepath.Join(outDir, "assistant.wav"))
	if err != nil || len(data) <= 44 || string(data[:4]) != "RIFF" {
		t.Fatal("assistant WAV missing")
	}
	events, err := os.ReadFile(filepath.Join(outDir, "events.jsonl"))
	if err != nil || !strings.Contains(string(events), "request_1_audio_end") || strings.Contains(string(events), "test-token") {
		t.Fatal("timings missing or token leaked")
	}
}
