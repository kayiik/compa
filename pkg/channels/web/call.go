package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/identity"
	"github.com/kayiik/compa/pkg/voicecall"
)

func (c *WebChannel) SetCallService(service voicecall.Service) {
	if service == nil {
		c.callService.Store(nil)
	} else {
		c.callService.Store(&service)
	}
}

type callInput struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}
type callPacket struct {
	kind int
	data []byte
}

func decodeCallJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("invalid trailing call JSON")
	}
	return nil
}

func writeCallFrame(conn *websocket.Conn, session string, frame voicecall.Frame) error {
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	if frame.PCM != nil {
		return conn.WriteMessage(websocket.BinaryMessage, frame.PCM)
	}
	return conn.WriteJSON(struct {
		Type      string `json:"type"`
		SessionID string `json:"session_id"`
		Timestamp int64  `json:"timestamp"`
		Payload   any    `json:"payload,omitempty"`
	}{frame.Type, session, time.Now().UnixMilli(), frame.Payload})
}

func (c *WebChannel) handleCall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.IsRunning() {
		http.Error(w, "channel not running", http.StatusServiceUnavailable)
		return
	}
	if !c.authenticate(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if c.upgrader.CheckOrigin != nil && !c.upgrader.CheckOrigin(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	sender := bus.SenderInfo{Platform: "web", PlatformID: "web-user", CanonicalID: identity.BuildCanonicalID("web", "web-user")}
	if !c.IsAllowedSender(sender) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	service := c.callService.Load()
	if service == nil {
		http.Error(w, "calls unavailable", http.StatusServiceUnavailable)
		return
	}
	id := r.URL.Query().Get("session_id")
	if id == "" || len(id) > 200 || !utf8.ValidString(id) || strings.TrimSpace(id) != id || strings.ContainsFunc(id, unicode.IsControl) {
		http.Error(w, "invalid session_id", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	c.callMu.Lock()
	if c.calls == nil {
		c.calls = make(map[string]context.CancelFunc)
	}
	limit := c.config.MaxConnections
	if limit <= 0 {
		limit = 100
	}
	if _, busy := c.calls[id]; busy {
		c.callMu.Unlock()
		http.Error(w, "call already running", http.StatusConflict)
		return
	}
	if len(c.calls) >= limit {
		c.callMu.Unlock()
		http.Error(w, "too many calls", http.StatusServiceUnavailable)
		return
	}
	c.calls[id] = cancel
	c.callMu.Unlock()
	defer func() { c.callMu.Lock(); delete(c.calls, id); c.callMu.Unlock() }()
	var headers http.Header
	if protocol := c.matchedSubprotocol(r); protocol != "" {
		headers = http.Header{"Sec-WebSocket-Protocol": {protocol}}
	}
	conn, err := c.upgrader.Upgrade(w, r, headers)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	packets := make(chan callPacket, 16)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer cancel()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			select {
			case packets <- callPacket{kind, data}:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() { cancel(); _ = conn.Close(); <-readDone }()
	var first callPacket
	select {
	case first = <-packets:
	case <-ctx.Done():
		return
	}
	var input callInput
	var payload struct {
		Language  string `json:"language"`
		Selection string `json:"selection"`
		Module    string `json:"module"`
	}
	if first.kind != websocket.TextMessage || decodeCallJSON(first.data, &input) != nil || input.Type != "call.start" || input.SessionID != "" && input.SessionID != id || len(input.Payload) > 0 && decodeCallJSON(input.Payload, &payload) != nil {
		return
	}
	owner := bus.InboundContext{Channel: c.Name(), ChatID: "web:" + id, ChatType: "direct", SenderID: "web-user", SenderIsOwner: true,
		Raw: map[string]string{"platform": "web", "session_id": id, bus.MetadataKeyModelSelection: strings.TrimSpace(payload.Selection), bus.MetadataKeySelectedModule: strings.TrimSpace(payload.Module)}}
	if err := writeCallFrame(conn, id, voicecall.Frame{Type: "call.state", Payload: map[string]string{"state": "connecting"}}); err != nil {
		return
	}
	stream, err := (*service).Open(ctx, voicecall.Start{SessionID: id, Owner: owner, Language: payload.Language})
	if err != nil {
		safe := voicecall.SafeError(err)
		_ = writeCallFrame(conn, id, voicecall.Frame{Type: "error", Payload: map[string]string{"code": safe.Code, "message": safe.Message}})
		end := voicecall.StartFailure(config.VoiceCallConfig{Fallback: safe.Fallback}, safe.Code)
		if safe.Fallback == "" {
			end.Fallback = config.VoiceCallFallbackNone
		}
		_ = writeCallFrame(conn, id, voicecall.Frame{Type: "call.ended", Payload: end})
		return
	}
	defer func() {
		_ = stream.Close("disconnected")
		select {
		case <-stream.Done():
		case <-time.After(16 * time.Second):
		}
	}()
	var pacing voicecall.PacingQueue
	working, speaking := false, false
	currentState := "listening"
	state := func() string {
		if speaking {
			return "speaking"
		}
		if working {
			return "working"
		}
		return "listening"
	}
	writeState := func() error {
		next := state()
		if next == currentState {
			return nil
		}
		currentState = next
		return writeCallFrame(conn, id, voicecall.Frame{Type: "call.state", Payload: map[string]string{"state": next}})
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if audio := pacing.Next(now); audio != nil {
				speaking = true
				if writeState() != nil {
					return
				}
				if writeCallFrame(conn, id, voicecall.Frame{PCM: audio}) != nil {
					return
				}
			} else if speaking && pacing.Empty() && pacing.Lead(now) == 0 {
				speaking = false
				if writeState() != nil {
					return
				}
			}
		case frame, ok := <-stream.Events():
			if !ok {
				return
			}
			if frame.PCM != nil {
				if pacing.Push(frame.PCM) != nil {
					_ = stream.Close("provider")
				}
				continue
			}
			if frame.Type == "call.flush" || frame.Type == "call.ended" {
				pacing.Flush()
				speaking = false
			}
			if task, ok := frame.Payload.(voicecall.Task); ok && frame.Type == "call.task" {
				working = task.Status != voicecall.TaskDone && task.Status != voicecall.TaskFailed && task.Status != voicecall.TaskStopped
			}
			if frame.Type == "call.state" {
				payload := map[string]any{"state": state()}
				if value, ok := frame.Payload.(map[string]any); ok {
					if muted, exists := value["muted"]; exists {
						payload["muted"] = muted
					}
				}
				frame.Payload = payload
			}
			if writeCallFrame(conn, id, frame) != nil || frame.Type == "call.ended" {
				return
			}
			if writeState() != nil {
				return
			}
		case packet := <-packets:
			if packet.kind == websocket.BinaryMessage {
				if stream.SendAudio(packet.data) != nil {
					_ = stream.Close("provider")
				}
				continue
			}
			input = callInput{}
			if packet.kind != websocket.TextMessage || decodeCallJSON(packet.data, &input) != nil || input.SessionID != "" && input.SessionID != id {
				_ = stream.Close("provider")
				continue
			}
			switch input.Type {
			case "ping":
				if writeCallFrame(conn, id, voicecall.Frame{Type: "pong"}) != nil {
					return
				}
			case "call.end":
				_ = stream.Close("owner")
			case "call.mute":
				var value struct {
					Muted *bool `json:"muted"`
				}
				if decodeCallJSON(input.Payload, &value) != nil || value.Muted == nil || stream.Mute(*value.Muted) != nil {
					_ = stream.Close("provider")
				}
			case "call.stop_task":
				var value struct {
					TaskID string `json:"task_id"`
				}
				if decodeCallJSON(input.Payload, &value) != nil || value.TaskID == "" || len(value.TaskID) > 200 || stream.StopTask(value.TaskID) != nil {
					_ = stream.Close("provider")
				}
			default:
				_ = stream.Close("provider")
			}
		}
	}
}

func (c *WebChannel) handleCallTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.IsRunning() {
		http.Error(w, "channel not running", http.StatusServiceUnavailable)
		return
	}
	if !c.authenticate(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if c.upgrader.CheckOrigin != nil && !c.upgrader.CheckOrigin(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	service := c.callService.Load()
	if service == nil {
		http.Error(w, "calls unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "application/json")
	if err := (*service).Test(ctx); err != nil {
		safe := voicecall.SafeError(err)
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": safe.Code, "message": safe.Message})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}
