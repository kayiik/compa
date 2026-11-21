// fake-extension is the keyless, loopback-only extension daemon for public UAT.
// It speaks the real extension protocol and forwards chat bodies/streams only
// to the harness's local fake upstream. It reads no provider environment.
package main

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kayiik/llm-provider-auth/tokenstore"
	core "github.com/kayiik/llmgw-core"
	"github.com/kayiik/llmgw-core/extension"
	"github.com/kayiik/llmgw-core/oauthflow"
)

const chatPath = "/__upstream/uat-extension/chat/completions"

var fixtureProviders = []extension.ProviderInfo{
	{ID: "uat-free", Name: "UAT Free Chat", Surfaces: []core.ModelSurface{core.ModelSurfaceChatCompletions}, Credential: extension.CredentialNone},
	{ID: "uat-token", Name: "UAT Token Chat", Surfaces: []core.ModelSurface{core.ModelSurfaceChatCompletions}, Credential: extension.CredentialToken},
	{ID: "uat-account", Name: "UAT Account Chat", Surfaces: []core.ModelSurface{core.ModelSurfaceChatCompletions}, Credential: extension.CredentialOAuth, HasOAuth: true, OAuthMethods: []oauthflow.Method{oauthflow.MethodManual}},
	{ID: "uat-speaker", Name: "UAT Speech", Surfaces: []core.ModelSurface{core.ModelSurfaceAudioSpeech}, Credential: extension.CredentialNone},
}

type daemon struct {
	secret   string
	upstream string
	client   *http.Client
}

func newDaemon(secret, upstream string) (*daemon, error) {
	parsed, err := url.Parse(upstream)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("upstream must be a loopback HTTP origin")
	}
	ip := net.ParseIP(parsed.Hostname())
	if ip == nil || !ip.IsLoopback() || parsed.Port() == "" || strings.TrimSpace(secret) == "" {
		return nil, errors.New("upstream needs a literal loopback address and port, and the daemon needs a shared secret")
	}
	return &daemon{
		secret: secret, upstream: strings.TrimRight(upstream, "/") + chatPath,
		client: &http.Client{
			Transport:     &http.Transport{Proxy: nil, ResponseHeaderTimeout: 5 * time.Second},
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (d *daemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+d.secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == extension.PathPrefix+"info" {
		writeJSON(w, extension.InfoResponse{Version: "public-uat", Providers: fixtureProviders})
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, extension.PathPrefix), "/")
	if !strings.HasPrefix(r.URL.Path, extension.PathPrefix) || len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	var provider *extension.ProviderInfo
	for i := range fixtureProviders {
		if fixtureProviders[i].ID == parts[0] {
			provider = &fixtureProviders[i]
			break
		}
	}
	if provider == nil {
		http.NotFound(w, r)
		return
	}
	operation := strings.Join(parts[1:], "/")
	if provider.ID == "uat-account" && r.Method == http.MethodPost && strings.HasPrefix(operation, "oauth/") {
		d.signIn(w, r, operation)
		return
	}
	if provider.Credential != extension.CredentialNone {
		expected := "uat-pasted-token"
		if provider.Credential == extension.CredentialOAuth {
			expected = "uat-oauth-token"
		}
		if r.Header.Get(extension.HeaderCredentialToken) != expected {
			http.Error(w, "fixture credential required", http.StatusUnauthorized)
			return
		}
	}
	if operation == "models" && r.Method == http.MethodGet {
		writeJSON(w, extension.ModelsResponse{Models: []core.ModelInfo{{ID: provider.ID + "-model"}}})
		return
	}
	if (operation == "stream" || operation == "invoke") && r.Method == http.MethodPost {
		if r.Header.Get(extension.HeaderSurface) != string(provider.Surfaces[0]) {
			http.Error(w, "wrong surface", http.StatusBadRequest)
			return
		}
		if provider.ID == "uat-speaker" {
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(silentWAV())
			return
		}
		d.chat(w, r, operation == "stream")
		return
	}
	http.NotFound(w, r)
}

func (d *daemon) signIn(w http.ResponseWriter, r *http.Request, operation string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	switch operation {
	case "oauth/start":
		var request extension.OAuthStartRequest
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.Method != oauthflow.MethodManual {
			http.Error(w, "manual fixture sign-in required", http.StatusBadRequest)
			return
		}
		writeJSON(w, extension.OAuthStartResponse{Authorization: oauthflow.Authorization{
			AuthorizationURL: "https://example.invalid/uat-sign-in", Secrets: oauthflow.Secrets{State: "uat-state"},
		}})
	case "oauth/exchange":
		var request extension.OAuthExchangeRequest
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.Code != "uat-code" || request.Flow.Secrets.State != "uat-state" {
			http.Error(w, "invalid fixture code", http.StatusBadRequest)
			return
		}
		writeJSON(w, extension.OAuthExchangeResponse{Record: tokenstore.Record{AccessToken: "uat-oauth-token", Expiry: time.Now().Add(time.Hour)}})
	default:
		http.NotFound(w, r)
	}
}

func (d *daemon) chat(w http.ResponseWriter, r *http.Request, stream bool) {
	var body map[string]json.RawMessage
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body) != nil || body == nil {
		http.Error(w, "invalid chat body", http.StatusBadRequest)
		return
	}
	body["stream"] = json.RawMessage(fmt.Sprint(stream))
	raw, _ := json.Marshal(body)
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, d.upstream, strings.NewReader(string(raw)))
	if err != nil {
		http.Error(w, "invalid fixture request", http.StatusInternalServerError)
		return
	}
	// Never forward the daemon secret or provider credential headers upstream.
	request.Header.Set("Content-Type", "application/json")
	response, err := d.client.Do(request)
	if err != nil {
		http.Error(w, "fixture upstream unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
	w.WriteHeader(response.StatusCode)
	reader := io.LimitReader(response.Body, 8<<20)
	buffer := make([]byte, 4096)
	for {
		n, readErr := reader.Read(buffer)
		if n > 0 {
			if _, err := w.Write(buffer[:n]); err != nil {
				return
			}
			if stream {
				if err := http.NewResponseController(w).Flush(); err != nil {
					return
				}
			}
		}
		if readErr != nil {
			return
		}
	}
}

func silentWAV() []byte {
	wav := make([]byte, 44+1600*2)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], 32000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(wav)-44))
	return wav
}

func main() {
	port := flag.Int("port", 0, "Loopback port (0 selects an available port)")
	secret := flag.String("secret", "", "Ephemeral UAT shared secret")
	upstream := flag.String("upstream", "", "Local harness origin")
	flag.Parse()
	if err := run(*port, *secret, *upstream); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(port int, secret, upstream string) error {
	handler, err := newDaemon(secret, upstream)
	if err != nil {
		return err
	}
	defer handler.client.CloseIdleConnections()
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Printf("UAT_EXTENSION_URL=http://%s\n", listener.Addr())
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
		return nil
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
