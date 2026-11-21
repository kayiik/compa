package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	core "github.com/kayiik/llmgw-core"
	"github.com/kayiik/llmgw-core/extension"
	"github.com/kayiik/llmgw-core/oauthflow"
)

func TestPublicFixtureProtocolAndStream(t *testing.T) {
	var upstreamCalls atomic.Int32
	release := make(chan struct{})
	defer close(release)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.URL.Path != chatPath || r.Header.Get("Authorization") != "" || r.Header.Get(extension.HeaderCredentialToken) != "" {
			t.Error("fixture leaked credentials or changed the local upstream route")
		}
		var body struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream {
			t.Errorf("stream request = %+v, %v", body, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"UAT_STREAM\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		_ = http.NewResponseController(w).Flush()
		// The daemon must forward a complete SSE record before upstream closes.
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(upstream.Close)
	handler, err := newDaemon("fixture-secret", upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(handler.client.CloseIdleConnections)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := extension.NewClient(extension.Config{BaseURL: server.URL, Secret: "fixture-secret"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := client.Info(t.Context())
	if err != nil || len(info.Providers) != 4 {
		t.Fatalf("info = %+v, %v", info, err)
	}
	for _, provider := range info.Providers {
		models, err := client.ListModels(t.Context(), provider.ID, nil)
		if provider.Credential == extension.CredentialNone {
			if err != nil || len(models) != 1 {
				t.Fatalf("keyless catalog %s = %+v, %v", provider.ID, models, err)
			}
		} else if err == nil {
			t.Fatalf("%s accepted a missing credential", provider.ID)
		}
	}
	models, err := client.ListModels(t.Context(), "uat-token", &core.Credential{Token: "uat-pasted-token"})
	if err != nil || len(models) != 1 {
		t.Fatalf("pasted-token catalog = %+v, %v", models, err)
	}
	// Exercise the actual extension client framing, not a fixture-only decoder.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := client.Stream(ctx, "uat-free", core.Request{Surface: core.ModelSurfaceChatCompletions, Model: "uat-free-model", Body: []byte(`{"messages":[],"stream":false}`), ContentType: "application/json"})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	frame, err := stream.Next()
	if err != nil || !strings.Contains(string(frame), "UAT_STREAM") {
		t.Fatalf("frame = %+v, %v", frame, err)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("upstream calls = %d", upstreamCalls.Load())
	}
	wrong, _ := extension.NewClient(extension.Config{BaseURL: server.URL, Secret: "wrong"})
	if _, err := wrong.Info(t.Context()); err == nil {
		t.Fatal("wrong daemon secret accepted")
	}
}

func TestFixtureManualSignInAndEgressBoundary(t *testing.T) {
	for _, address := range []string{"https://127.0.0.1:1", "http://example.com:80", "http://localhost:1", "http://127.0.0.1:1/private", "http://user:secret@127.0.0.1:1", "http://127.0.0.1:1?secret=x"} {
		if _, err := newDaemon("fixture-secret", address); err == nil {
			t.Errorf("accepted non-origin or non-literal-loopback upstream %s", address)
		}
	}
	handler, err := newDaemon("fixture-secret", "http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(handler.client.CloseIdleConnections)
	request := func(route, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, extension.PathPrefix+"uat-account/"+route, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer fixture-secret")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	start := request("oauth/start", `{"method":"manual"}`)
	var response extension.OAuthStartResponse
	if start.Code != 200 || json.Unmarshal(start.Body.Bytes(), &response) != nil || response.Authorization.Secrets.State != "uat-state" {
		t.Fatalf("start = %s", start.Body)
	}
	flow := oauthflow.Flow{Secrets: response.Authorization.Secrets}
	raw, _ := json.Marshal(extension.OAuthExchangeRequest{Code: "uat-code", Flow: flow})
	complete := request("oauth/exchange", string(raw))
	var exchanged extension.OAuthExchangeResponse
	if complete.Code != 200 || json.Unmarshal(complete.Body.Bytes(), &exchanged) != nil || exchanged.Record.AccessToken != "uat-oauth-token" {
		t.Fatalf("exchange = %s", complete.Body)
	}
	if request("oauth/exchange", `{"code":"wrong"}`).Code != http.StatusBadRequest {
		t.Fatal("invalid code accepted")
	}
}
