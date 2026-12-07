package gateway

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/gorilla/websocket"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/logger"
	"github.com/kayiik/compa/pkg/modelservice"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/geminilive"
	"github.com/kayiik/compa/pkg/realtime/gptlive"
	"github.com/kayiik/compa/pkg/voicecall"
)

func resolveCallTarget(_ context.Context, cfg *config.Config) (voicecall.TalkerTarget, error) {
	return callTarget(cfg, modelservice.ResolveCredentialReference)
}

func callTarget(cfg *config.Config, credential func(string) (string, error)) (voicecall.TalkerTarget, error) {
	fail := func(code string) (voicecall.TalkerTarget, error) {
		end := voicecall.StartFailure(cfg.Voice.Call, code)
		return voicecall.TalkerTarget{}, &voicecall.ServiceError{Code: end.ErrorCode, Message: end.Message}
	}
	target, err := config.ParseExactModelTarget(cfg.Voice.Call.Target)
	if err != nil {
		return fail("not_configured")
	}
	var instance *config.ProviderInstanceConfig
	for _, candidate := range cfg.ProviderInstances {
		if candidate != nil && candidate.ID == target.InstanceID {
			instance = candidate
			break
		}
	}
	if instance == nil || instance.State != config.ProviderInstanceStateEnabled {
		return fail("not_configured")
	}
	protocol, err := cfg.Voice.Call.ResolveProtocol(instance)
	if err != nil || protocol != config.VoiceCallProtocolGPTLive && protocol != config.VoiceCallProtocolGeminiLive {
		return fail("not_configured")
	}
	endpoint := strings.TrimSpace(instance.Endpoint)
	if endpoint == "" && strings.EqualFold(instance.ProviderKind, "openai") {
		endpoint = "https://api.openai.com/v1"
	}
	if endpoint == "" && (strings.EqualFold(instance.ProviderKind, "google") || strings.EqualFold(instance.ProviderKind, "gemini")) {
		endpoint = "https://generativelanguage.googleapis.com"
	}
	var address string
	if protocol == config.VoiceCallProtocolGeminiLive {
		address, err = geminiCallWebSocketURL(endpoint)
	} else {
		address, err = callWebSocketURL(endpoint)
	}
	if err != nil {
		return fail("provider")
	}
	key := ""
	if ref := strings.TrimSpace(instance.AuthConnectionRef); ref != "" {
		key, err = credential(ref)
		if err != nil {
			return fail("auth")
		}
		logger.RegisterSecret(key)
	}
	headers := make(http.Header)
	for name, value := range instance.Headers {
		headers.Set(name, value)
		logger.RegisterSecret(value)
	}
	dialer := *websocket.DefaultDialer
	if instance.Runtime != nil && strings.TrimSpace(instance.Runtime.Proxy) != "" {
		proxy, err := url.Parse(instance.Runtime.Proxy)
		if err != nil {
			return fail("provider")
		}
		dialer.Proxy = http.ProxyURL(proxy)
	}
	var talker realtime.Talker
	if protocol == config.VoiceCallProtocolGeminiLive {
		talker, err = geminilive.New(geminilive.Options{URL: address, APIKey: key, Headers: headers, Dialer: &dialer})
	} else {
		talker, err = gptlive.New(gptlive.Options{URL: address, APIKey: key, Headers: headers, Dialer: &dialer})
	}
	if err != nil {
		return fail("provider")
	}
	return voicecall.TalkerTarget{Talker: talker, Config: realtime.Config{Model: target.ModelID, Store: false}, Provider: instance.ProviderKind, Model: target.ModelID}, nil
}

func geminiCallWebSocketURL(endpoint string) (string, error) {
	fail := func() (string, error) {
		return "", &voicecall.ServiceError{Code: "provider", Message: "The Gemini call provider endpoint is invalid."}
	}
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fail()
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "ws", "wss":
	default:
		return fail()
	}
	path := strings.TrimRight(u.Path, "/")
	if strings.Contains(path, "/ws/google.ai.generativelanguage.") {
		if !strings.HasSuffix(path, ".GenerativeService.BidiGenerateContent") {
			return fail()
		}
	} else {
		for _, suffix := range []string{"/v1beta/openai", "/v1alpha/openai", "/v1beta", "/v1alpha"} {
			if strings.HasSuffix(path, suffix) {
				path = strings.TrimSuffix(path, suffix)
				break
			}
		}
		path += "/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent"
	}
	u.Path, u.RawPath = path, ""
	return u.String(), nil
}

func callWebSocketURL(endpoint string) (string, error) {
	fail := func() (string, error) {
		return "", &voicecall.ServiceError{Code: "provider", Message: "The call provider endpoint is invalid."}
	}
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fail()
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "ws", "wss":
	default:
		return fail()
	}
	path := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(path, "/live/sessions") {
		path += "/live/sessions"
	}
	u.Path, u.RawPath = path, ""
	return u.String(), nil
}
