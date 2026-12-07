package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestM4RoomsAndHandoffs(t *testing.T) {
	mux := computeMux(t)
	computeCall(mux, "PUT", "/api/compute/enabled", `{"enabled":true}`)
	computeCall(mux, "POST", "/api/compitas", `{"name":"Ana","compute_id":"this-computer","isolation":"shared","approvals":"open"}`)
	computeCall(mux, "POST", "/api/compitas", `{"name":"Bo","compute_id":"this-computer","isolation":"shared","approvals":"open"}`)

	rec := computeCall(mux, "POST", "/api/m4/rooms", `{"name":"Release","lead":"ana","members":["ana","bo"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create room = %d %s", rec.Code, rec.Body)
	}
	var created struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.RoomID == "" {
		t.Fatalf("room response = %s, %v", rec.Body, err)
	}

	if rec := computeCall(mux, "POST", "/api/m4/rooms/"+created.RoomID+"/handoff", `{"from":"ana","to":"bo","artifact":"report.md","revision":1}`); rec.Code != http.StatusCreated {
		t.Fatalf("handoff = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/m4/rooms/"+created.RoomID+"/archive", "{}"); rec.Code != http.StatusOK {
		t.Fatalf("archive = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/m4/rooms/"+created.RoomID+"/restore", "{}"); rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body)
	}
}

func TestM4PlaybooksAndTemplates(t *testing.T) {
	mux := computeMux(t)
	computeCall(mux, "PUT", "/api/compute/enabled", `{"enabled":true}`)
	computeCall(mux, "POST", "/api/compitas", `{"name":"Ana","compute_id":"this-computer","isolation":"shared","approvals":"open"}`)

	rec := computeCall(mux, "POST", "/api/m4/playbooks", `{"name":"Release","steps":[{"type":"compita","compita_id":"ana","prompt":"Build"},{"type":"approval","prompt":"Owner approval"},{"type":"artifact","artifact":"release.md"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create playbook = %d %s", rec.Code, rec.Body)
	}
	var playbook struct {
		PlaybookID string `json:"playbook_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &playbook); err != nil || playbook.PlaybookID == "" {
		t.Fatalf("playbook response = %s, %v", rec.Body, err)
	}
	if rec := computeCall(mux, "POST", "/api/m4/playbooks/"+playbook.PlaybookID+"/run", `{"trigger":"manual","owner":"owner"}`); rec.Code != http.StatusCreated {
		t.Fatalf("run playbook = %d %s", rec.Code, rec.Body)
	}

	if rec := computeCall(mux, "GET", "/api/m4/templates", ""); rec.Code != http.StatusOK || !jsonBytesContain(rec.Body.Bytes(), "Morning Brief") {
		t.Fatalf("templates = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/m4/templates/morning-brief/install", `{}`); rec.Code != http.StatusCreated {
		t.Fatalf("install template = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/m4/save-chat", `{"name":"Release helper","chat":"User: prepare release\nCompita: ready","routine":true}`); rec.Code != http.StatusCreated {
		t.Fatalf("save chat = %d %s", rec.Code, rec.Body)
	}
	rec = computeCall(mux, "POST", "/api/m4/save-chat", `{"name":"Release helper","chat":"User: v2","routine":true}`)
	if rec.Code != http.StatusCreated || !jsonBytesContain(rec.Body.Bytes(), `"version":2`) {
		t.Fatalf("second save chat = %d %s", rec.Code, rec.Body)
	}
	rec = computeCall(mux, "GET", "/api/m4/routines", "")
	if !jsonBytesContain(rec.Body.Bytes(), `"enabled":false`) || jsonBytesContain(rec.Body.Bytes(), `"enabled":true`) {
		t.Fatalf("routines must be disabled by default: %s", rec.Body)
	}

	rec = computeCall(mux, "POST", "/api/m4/playbooks", `{"name":"Gated","steps":[{"type":"approval","prompt":"Owner approval"},{"type":"artifact","artifact":"x.md"}]}`)
	var gated struct {
		PlaybookID string `json:"playbook_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &gated)
	rec = computeCall(mux, "POST", "/api/m4/playbooks/"+gated.PlaybookID+"/run", `{}`)
	var run struct {
		RunID string `json:"run_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &run)
	if rec := computeCall(mux, "POST", "/api/m4/playbook-runs/"+run.RunID+"/advance", `{"state":"completed"}`); rec.Code != http.StatusConflict {
		t.Fatalf("approval bypass = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/m4/playbook-runs/"+run.RunID+"/advance", `{"state":"approved"}`); rec.Code != http.StatusOK {
		t.Fatalf("approved advance = %d %s", rec.Code, rec.Body)
	}
}

func TestM4ConnectorsAndOnboarding(t *testing.T) {
	mux := computeMux(t)
	computeCall(mux, "PUT", "/api/compute/enabled", `{"enabled":true}`)
	computeCall(mux, "POST", "/api/compitas", `{"name":"Ana","compute_id":"this-computer","isolation":"shared","approvals":"open"}`)

	if rec := computeCall(mux, "GET", "/api/m4/connectors", ""); rec.Code != http.StatusOK || !jsonBytesContain(rec.Body.Bytes(), "GitHub") {
		t.Fatalf("connector catalog = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/compitas/ana/connectors/github", `{"read_only":false,"token":"ghp_test"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("writable connector = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/compitas/ana/connectors/github", `{"read_only":true,"token":"ghp_test"}`); rec.Code != http.StatusCreated {
		t.Fatalf("configure connector = %d %s", rec.Code, rec.Body)
	} else if jsonBytesContain(rec.Body.Bytes(), "ghp_test") {
		t.Fatalf("connector response leaked the token: %s", rec.Body)
	}
	if rec := computeCall(mux, "GET", "/api/m4/onboarding", ""); rec.Code != http.StatusOK {
		t.Fatalf("onboarding = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/m4/onboarding/verify", `{"target":"ollama:qwen3:8b"}`); rec.Code != http.StatusBadRequest && rec.Code != http.StatusOK {
		t.Fatalf("onboarding verify = %d %s", rec.Code, rec.Body)
	}
}

func jsonBytesContain(body []byte, text string) bool {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return false
	}
	raw, _ := json.Marshal(value)
	return stringContains(string(raw), text)
}

func stringContains(s, text string) bool {
	for i := 0; i+len(text) <= len(s); i++ {
		if s[i:i+len(text)] == text {
			return true
		}
	}
	return false
}
