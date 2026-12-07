package geminilive

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kayiik/compa/pkg/realtime"
)

func TestFixtureSetupDelegationStreamingResponsesAndNormalClose(t *testing.T) {
	setup := make(chan map[string]any, 1)
	commands := make(chan map[string]any, 16)
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		if r.Header.Get("x-goog-api-key") != "fixture-key" || r.URL.RawQuery != "" {
			t.Error("credential must use the server-side header")
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		defer close(commands)
		var first map[string]any
		if conn.ReadJSON(&first) != nil {
			return
		}
		setup <- first
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]string{"sessionId": "gemini-fixture"}})
		for _, event := range []map[string]any{
			{"serverContent": map[string]any{"inputTranscription": map[string]string{"text": "Read the test file"}, "outputTranscription": map[string]string{"text": "Checking"}, "modelTurn": map[string]any{"parts": []map[string]any{{"text": "PRIVATE THOUGHT MUST NOT BE CAPTIONED", "thought": true}, {"inlineData": map[string]string{"mimeType": "audio/pcm;rate=24000", "data": base64.StdEncoding.EncodeToString([]byte{0, 0, 1, 0})}}}}}},
			{"toolCall": map[string]any{"functionCalls": []map[string]any{{"id": "d1", "name": "delegate", "args": map[string]string{"request": "Read the test file"}}}}},
			{"usageMetadata": map[string]int{"promptTokenCount": 10, "responseTokenCount": 2, "totalTokenCount": 12}},
			{"serverContent": map[string]bool{"interrupted": true}},
		} {
			_ = conn.WriteJSON(event)
		}
		for {
			var command map[string]any
			if conn.ReadJSON(&command) != nil {
				return
			}
			commands <- command
		}
	}))
	defer server.Close()
	talker, err := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http"), APIKey: "fixture-key"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := talker.Start(ctx, realtime.Config{Model: "gemini-2.5-flash-native-audio-latest", Voice: "Puck", Instructions: "Owner-only tools", History: []realtime.Message{{Role: "user", Text: "past context"}}})
	if err != nil {
		t.Fatal(err)
	}
	first := <-setup
	config := first["setup"].(map[string]any)
	if config["model"] != "models/gemini-2.5-flash-native-audio-latest" {
		t.Fatal("POC model was not preserved")
	}
	tools := config["tools"].([]any)
	declaration := tools[0].(map[string]any)["functionDeclarations"].([]any)[0].(map[string]any)
	if declaration["name"] != "delegate" || declaration["behavior"] != "NON_BLOCKING" {
		t.Fatal("talker got direct tools or blocking delegation")
	}
	if _, exists := config["store"]; exists {
		t.Fatal("invented unsupported storage setting")
	}
	counts := make(map[string]int)
	for counts["interrupt"] == 0 {
		select {
		case event := <-session.Events():
			switch value := event.(type) {
			case realtime.Started:
				counts["started"]++
			case realtime.Transcript:
				if strings.Contains(value.Text, "PRIVATE") {
					t.Fatal("thought text leaked")
				}
				counts[string(value.Speaker)]++
			case realtime.Audio:
				counts["audio"]++
			case realtime.Delegation:
				if value.Text != "Read the test file" || value.ID != "d1" {
					t.Fatal("request text/id lost")
				}
				counts["delegation"]++
			case realtime.TokenUsage:
				if value.TotalTokens != 12 {
					t.Fatal("usage snapshot changed")
				}
				counts["tokens"]++
			case realtime.Interrupted:
				counts["interrupt"]++
			case realtime.Usage:
				t.Fatal("token counts were fabricated as billable seconds")
			}
		case <-ctx.Done():
			t.Fatal("fixture event mapping stalled")
		}
	}
	for _, kind := range []string{"started", "owner", "assistant", "audio", "delegation", "tokens", "interrupt"} {
		if counts[kind] != 1 {
			t.Fatalf("missing %s", kind)
		}
	}
	if err := session.SendAudio([]byte{1, 0}); err != nil {
		t.Fatal(err)
	}
	if err := session.SetMuted(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := session.SendAudio([]byte{2, 0}); err != nil {
		t.Fatal(err)
	} // deliberately suppressed while muted
	if err := session.SetMuted(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := session.Note(ctx, "d1", "Progress: checking"); err != nil {
		t.Fatal(err)
	}
	if err := session.Commentary(ctx, "d1", "Result: file checked"); err != nil {
		t.Fatal(err)
	}
	if err := session.(realtime.DelegationCompleter).CompleteDelegation(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	closed, err := session.Close(ctx)
	if err != nil || closed.Reason != "close_requested" || closed.Usage.Seconds != 0 {
		t.Fatalf("close confirmation: %+v %v", closed, err)
	}
	responses := []map[string]any{}
	audios := 0
	history := false
	muted := false
	for command := range commands {
		if content, ok := command["clientContent"].(map[string]any); ok {
			history = content["turnComplete"] == false
		}
		if input, ok := command["realtimeInput"].(map[string]any); ok {
			if input["audio"] != nil {
				audios++
			}
			if input["audioStreamEnd"] == true {
				muted = true
			}
		}
		if tool, ok := command["toolResponse"].(map[string]any); ok {
			for _, response := range tool["functionResponses"].([]any) {
				responses = append(responses, response.(map[string]any))
			}
		}
	}
	if !history || !muted || audios != 1 || len(responses) != 3 || connections.Load() != 1 {
		t.Fatalf("history/audio/mute/updates: %v %v %d %+v", history, muted, audios, responses)
	}
	if responses[0]["scheduling"] != "SILENT" || responses[0]["willContinue"] != true || responses[1]["scheduling"] != "WHEN_IDLE" || responses[1]["willContinue"] != true || responses[2]["scheduling"] != "SILENT" || responses[2]["willContinue"] != false {
		t.Fatal("async progress/final semantics are incorrect")
	}
	for _, response := range responses {
		if response["id"] != "d1" || response["name"] != "delegate" {
			t.Fatal("function response correlation lost")
		}
	}
}

func TestFixtureCancellationDoesNotInventAStopOrReuseCancelledFunctionID(t *testing.T) {
	updates := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var request any
		_ = conn.ReadJSON(&request)
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		_ = conn.WriteJSON(map[string]any{"toolCall": map[string]any{"functionCalls": []map[string]any{{"id": "d1", "name": "delegate", "args": map[string]string{"request": "check the file"}}}}})
		_ = conn.WriteJSON(map[string]any{"toolCallCancellation": map[string]any{"ids": []string{"d1"}}, "serverContent": map[string]bool{"interrupted": true}})
		var response map[string]any
		if conn.ReadJSON(&response) == nil {
			updates <- response
		}
		for conn.ReadJSON(&request) == nil {
		}
	}))
	defer server.Close()
	talker, _ := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http")})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := talker.Start(ctx, realtime.Config{Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for {
		event := <-session.Events()
		if _, ok := event.(realtime.Interrupted); ok {
			break
		}
	}
	if err := session.Commentary(ctx, "d1", "Result: verified result"); err != nil {
		t.Fatal(err)
	}
	select {
	case update := <-updates:
		if update["toolResponse"] != nil || update["clientContent"] == nil {
			t.Fatal("cancelled provider function ID reused")
		}
	case <-ctx.Done():
		t.Fatal("cancelled task result was dropped")
	}
	if _, err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestFixtureQuotaFailsFastAndErrorsAreSanitized(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.Error(w, "private-provider-key", http.StatusTooManyRequests)
	}))
	defer server.Close()
	talker, _ := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http")})
	_, err := talker.Start(context.Background(), realtime.Config{Model: "test"})
	var reported *realtime.Error
	if !errors.As(err, &reported) || reported.Code != "quota" || attempts.Load() != 1 || strings.Contains(err.Error(), "private-provider-key") {
		t.Fatalf("quota policy: %v", err)
	}
}

func TestFixtureMalformedMessagesAndMissingPeerCloseRemainUnconfirmed(t *testing.T) {
	for _, raw := range []string{
		`{"toolCall":{"functionCalls":[{"id":"unsafe","name":"exec","args":{"request":"run directly"}}]}}`,
		`{"serverContent":{"modelTurn":{"parts":[{"inlineData":{"mimeType":"audio/pcm;rate=16000","data":"AAAAAA=="}}]}}}`,
		`{"error":{"code":403,"message":"private-provider-key"}}`,
		"",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			var request any
			_ = conn.ReadJSON(&request)
			_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
			if raw != "" {
				_ = conn.WriteMessage(websocket.TextMessage, []byte(raw))
			}
		}))
		talker, _ := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http")})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		session, err := talker.Start(ctx, realtime.Config{Model: "test"})
		if err != nil {
			cancel()
			server.Close()
			t.Fatal(err)
		}
		var reported *realtime.Error
		for event := range session.Events() {
			if value, ok := event.(realtime.Error); ok {
				reported = &value
			}
			if _, ok := event.(realtime.Delegation); ok {
				t.Error("provider's direct tool call reached the agent")
			}
		}
		_, err = session.Close(ctx)
		cancel()
		server.Close()
		if err == nil || reported == nil || strings.Contains(reported.Message, "private-provider-key") {
			t.Fatalf("unsafe/unconfirmed provider message accepted: %+v %v", reported, err)
		}
	}
}

func TestLivePOCStartDelegateAndClose(t *testing.T) {
	key := os.Getenv("COMPA_TEST_GEMINI_KEY")
	if key == "" || os.Getenv("COMPA_TEST_GEMINI_APPROVED") != "1" {
		t.Skip("requires explicitly authorized POC credential")
	}
	model := os.Getenv("COMPA_TEST_GEMINI_MODEL")
	if model == "" {
		model = "gemini-2.5-flash-native-audio-latest"
	}
	talker, err := New(Options{APIKey: key})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	session, err := talker.Start(ctx, realtime.Config{Model: model, Voice: "Puck", Instructions: "You are a concise test assistant. For any file request always call delegate. Never invent a backend result. Say verified backend results briefly."})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_, _ = session.Close(closeCtx)
	}()
	t.Log("Gemini setup complete")
	if err := session.(*Session).write(ctx, map[string]any{"realtimeInput": map[string]string{"text": "Please check the file named sample.txt through the backend."}}); err != nil {
		t.Fatal(err)
	}
	delegated, audio, result := false, false, false
	var spoken strings.Builder
	for !(delegated && audio && result) {
		select {
		case event, ok := <-session.Events():
			if !ok {
				t.Fatal("provider ended before delegation/audio")
			}
			switch value := event.(type) {
			case realtime.Delegation:
				delegated = true
				t.Log("Gemini delegated the synthetic file request")
				if err := session.Note(ctx, value.ID, "Progress: local synthetic test running"); err != nil {
					t.Fatal(err)
				}
				if err := session.Commentary(ctx, value.ID, "Result: The local synthetic test completed successfully."); err != nil {
					t.Fatal(err)
				}
				if err := session.(realtime.DelegationCompleter).CompleteDelegation(ctx, value.ID); err != nil {
					t.Fatal(err)
				}
			case realtime.Audio:
				if len(value.PCM) > 0 {
					audio = true
				}
			case realtime.Transcript:
				if value.Speaker == realtime.SpeakerAssistant {
					spoken.WriteString(strings.ToLower(value.Text))
					text := spoken.String()
					result = strings.Contains(text, "test") && (strings.Contains(text, "success") || strings.Contains(text, "complet"))
				}
			case realtime.Error:
				t.Fatalf("provider error code: %s", value.Code)
			case realtime.TokenUsage:
				t.Logf("provider token snapshot: prompt=%d output=%d total=%d", value.PromptTokens, value.ResponseTokens, value.TotalTokens)
			}
		case <-ctx.Done():
			t.Fatal("bounded Gemini probe timed out")
		}
	}
	closed, err := session.Close(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Gemini probe complete: delegated=%v audio=%v result_transcript=%v close=%s", delegated, audio, result, closed.Reason)
}
