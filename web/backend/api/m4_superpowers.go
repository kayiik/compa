package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kayiik/compa/pkg/compute"
	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/modelservice"
)

type m4Template struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Markdown    string `json:"markdown"`
}

var m4Templates = []m4Template{
	{
		ID: "morning-brief", Name: "Morning Brief",
		Description: "Summarize goals, urgent work, calendar and inbox.",
		Markdown:    "# Morning Brief\n\nPrepare a concise morning brief:\n- Review the current objective\n- Summarize urgent open work\n- Suggest the three next actions\n- Mark anything that needs owner approval\n",
	},
	{
		ID: "pr-triage", Name: "PR Triage",
		Description: "Review pull requests and rank them for merge readiness.",
		Markdown:    "# PR Triage\n\nTriage pull requests:\n- Summarize changed behavior\n- Identify P0/P1/P2 risks\n- Check tests and CI\n- Recommend merge, revise, or block\n",
	},
	{
		ID: "web-researcher", Name: "Web Researcher",
		Description: "Run bounded web research and cite sources.",
		Markdown:    "# Web Researcher\n\nResearch the requested topic:\n- Use authoritative sources\n- Separate facts from inference\n- Cite every important claim\n- Finish with a concise answer and unresolved gaps\n",
	},
	{
		ID: "doc-cleaner", Name: "Doc Cleaner",
		Description: "Clean, tighten and preserve documents.",
		Markdown:    "# Doc Cleaner\n\nClean the requested document:\n- Preserve meaning and structure\n- Remove repetition\n- Fix unclear wording\n- Show a summary of edits\n",
	},
	{
		ID: "qa-reviewer", Name: "QA Reviewer",
		Description: "Turn requirements into executable acceptance checks.",
		Markdown:    "# QA Reviewer\n\nReview the requested change:\n- Restate acceptance criteria\n- Identify edge cases\n- Add or update focused tests\n- Report evidence and remaining gaps\n",
	},
}

type m4Connector struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"read_only"`
	Status      string `json:"status"`
}

var m4Connectors = []m4Connector{
	{ID: "github", Name: "GitHub", Description: "Read and triage issues and pull requests.", ReadOnly: true, Status: "available"},
	{ID: "mail", Name: "Mail", Description: "Read mail and draft replies.", ReadOnly: true, Status: "coming_soon"},
	{ID: "calendar", Name: "Calendar", Description: "Read availability and calendar events.", ReadOnly: true, Status: "coming_soon"},
	{ID: "drive", Name: "Drive", Description: "Read shared documents.", ReadOnly: true, Status: "coming_soon"},
	{ID: "notion", Name: "Notion", Description: "Read workspace pages and databases.", ReadOnly: true, Status: "coming_soon"},
}

var m4NameSanitizer = regexp.MustCompile(`[^a-z0-9-]+`)

func m4Slug(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = m4NameSanitizer.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-")
	if len(name) > 64 {
		name = strings.Trim(name[:64], "-")
	}
	if name == "" {
		return "saved-chat"
	}
	return name
}

func (h *Handler) registerM4SuperpowerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/m4/rooms", h.handleM4RoomList)
	mux.HandleFunc("POST /api/m4/rooms", h.handleM4RoomCreate)
	mux.HandleFunc("GET /api/m4/rooms/{id}", h.handleM4RoomGet)
	mux.HandleFunc("POST /api/m4/rooms/{id}/reassign", h.handleM4RoomReassign)
	mux.HandleFunc("POST /api/m4/rooms/{id}/archive", h.handleM4RoomArchive)
	mux.HandleFunc("POST /api/m4/rooms/{id}/restore", h.handleM4RoomRestore)
	mux.HandleFunc("POST /api/m4/rooms/{id}/handoff", h.handleM4RoomHandoff)

	mux.HandleFunc("GET /api/m4/playbooks", h.handleM4PlaybookList)
	mux.HandleFunc("POST /api/m4/playbooks", h.handleM4PlaybookCreate)
	mux.HandleFunc("GET /api/m4/playbooks/{id}", h.handleM4PlaybookGet)
	mux.HandleFunc("POST /api/m4/playbooks/{id}/archive", h.handleM4PlaybookArchive)
	mux.HandleFunc("POST /api/m4/playbooks/{id}/restore", h.handleM4PlaybookRestore)
	mux.HandleFunc("POST /api/m4/playbooks/{id}/run", h.handleM4PlaybookRun)
	mux.HandleFunc("POST /api/m4/playbook-runs/{id}/advance", h.handleM4PlaybookAdvance)

	mux.HandleFunc("GET /api/m4/templates", h.handleM4TemplateList)
	mux.HandleFunc("POST /api/m4/templates/{id}/install", h.handleM4TemplateInstall)
	mux.HandleFunc("POST /api/m4/save-chat", h.handleM4SaveChat)
	mux.HandleFunc("GET /api/m4/routines", h.handleM4RoutineList)
	mux.HandleFunc("POST /api/m4/routines/{id}/enabled", h.handleM4RoutineEnabled)

	mux.HandleFunc("GET /api/m4/connectors", h.handleM4ConnectorList)
	mux.HandleFunc("POST /api/compitas/{id}/connectors/{kind}", h.handleM4ConnectorConfigure)

	mux.HandleFunc("GET /api/m4/onboarding", h.handleM4Onboarding)
	mux.HandleFunc("POST /api/m4/onboarding/verify", h.handleM4OnboardingVerify)
}

func openM4Ledger(w http.ResponseWriter) (*controlledger.Ledger, bool) {
	l, err := controlledger.Open(config.GetHome())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return l, true
}

func (h *Handler) handleM4RoomList(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	rooms, err := l.ListRooms(r.URL.Query().Get("status"))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms})
}

func (h *Handler) handleM4RoomCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string   `json:"name"`
		Lead    string   `json:"lead"`
		Members []string `json:"members"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	room, err := l.CreateRoom(req.Name, req.Lead, req.Members)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, room)
}

func (h *Handler) handleM4RoomGet(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	room, err := l.GetRoom(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	handoffs, err := l.ListRoomHandoffs(room.RoomID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": room, "handoffs": handoffs})
}

func (h *Handler) handleM4RoomReassign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Lead string `json:"lead"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.ReassignRoomLead(r.PathValue("id"), req.Lead); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	room, _ := l.GetRoom(r.PathValue("id"))
	writeJSON(w, http.StatusOK, room)
}

func (h *Handler) handleM4RoomArchive(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.ArchiveRoom(r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	room, _ := l.GetRoom(r.PathValue("id"))
	writeJSON(w, http.StatusOK, room)
}

func (h *Handler) handleM4RoomRestore(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.RestoreRoom(r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	room, _ := l.GetRoom(r.PathValue("id"))
	writeJSON(w, http.StatusOK, room)
}

func (h *Handler) handleM4RoomHandoff(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From     string `json:"from"`
		To       string `json:"to"`
		Artifact string `json:"artifact"`
		Revision int    `json:"revision"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	handoff, err := l.HandoffRoom(r.PathValue("id"), req.From, req.To, req.Artifact, req.Revision)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, controlledger.ErrRoomNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, handoff)
}

func (h *Handler) handleM4PlaybookList(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	playbooks, err := l.ListPlaybooks(r.URL.Query().Get("status"))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"playbooks": playbooks})
}

func (h *Handler) handleM4PlaybookCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string                       `json:"name"`
		Steps []controlledger.PlaybookStep `json:"steps"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	playbook, err := l.CreatePlaybook(req.Name, req.Steps)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, playbook)
}

func (h *Handler) handleM4PlaybookGet(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	playbook, err := l.GetPlaybook(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, playbook)
}

func (h *Handler) handleM4PlaybookArchive(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.ArchivePlaybook(r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	playbook, _ := l.GetPlaybook(r.PathValue("id"))
	writeJSON(w, http.StatusOK, playbook)
}

func (h *Handler) handleM4PlaybookRestore(w http.ResponseWriter, r *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.RestorePlaybook(r.PathValue("id")); err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	playbook, _ := l.GetPlaybook(r.PathValue("id"))
	writeJSON(w, http.StatusOK, playbook)
}

func (h *Handler) handleM4PlaybookRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Trigger string `json:"trigger"`
		Owner   string `json:"owner"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	run, err := l.StartPlaybookRun(r.PathValue("id"), req.Trigger, req.Owner)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (h *Handler) handleM4PlaybookAdvance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		State string `json:"state"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	run, err := l.AdvancePlaybookRun(r.PathValue("id"), req.State)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, controlledger.ErrApprovalRequired):
			status = http.StatusConflict
		case errors.Is(err, controlledger.ErrPlaybookRunNotFound), errors.Is(err, controlledger.ErrPlaybookNotFound):
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) handleM4TemplateList(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"templates": m4Templates})
}

func (h *Handler) handleM4TemplateInstall(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var template *m4Template
	for i := range m4Templates {
		if m4Templates[i].ID == r.PathValue("id") {
			template = &m4Templates[i]
			break
		}
	}
	if template == nil {
		writeJSONError(w, http.StatusNotFound, "template not found")
		return
	}
	slug := m4Slug(template.ID)
	target := filepath.Join(cfg.WorkspacePath(), "skills", slug)
	skillPath := filepath.Join(target, "SKILL.md")
	if _, err := os.Stat(skillPath); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"skill": slug, "name": template.Name, "version": readM4SkillVersion(target),
		})
		return
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %s\norigin: m4-template\nversion: 1\n---\n\n%s", slug, template.Description, template.Markdown)
	if err := os.WriteFile(skillPath, []byte(content), 0o600); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"skill": slug, "name": template.Name, "version": 1,
	})
}

func readM4SkillVersion(target string) int {
	raw, err := os.ReadFile(filepath.Join(target, ".m4-version.json"))
	if err != nil {
		if _, statErr := os.Stat(filepath.Join(target, "SKILL.md")); statErr == nil {
			return 1
		}
		return 0
	}
	var meta struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &meta) != nil || meta.Version < 1 {
		return 1
	}
	return meta.Version
}

func (h *Handler) handleM4SaveChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		Chat    string `json:"chat"`
		Routine bool   `json:"routine"`
		Trigger string `json:"trigger"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Chat = strings.TrimSpace(req.Chat)
	if req.Name == "" || req.Chat == "" {
		writeJSONError(w, http.StatusBadRequest, "name and chat are required")
		return
	}
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slug := m4Slug(req.Name)
	target := filepath.Join(cfg.WorkspacePath(), "skills", slug)
	version := readM4SkillVersion(target) + 1
	if err := os.MkdirAll(target, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: Saved Chat skill\norigin: m4-save-chat\nversion: %d\n---\n\n# %s\n\nUse this conversation pattern:\n\n%s\n", slug, version, req.Name, req.Chat)
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte(content), 0o600); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Keep every saved version so a routine pinned to skill_version N stays resolvable.
	versionsDir := filepath.Join(target, "versions")
	if err := os.MkdirAll(versionsDir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(versionsDir, fmt.Sprintf("v%d.md", version)), []byte(content), 0o600); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	meta, _ := json.Marshal(map[string]any{"version": version})
	if err := os.WriteFile(filepath.Join(target, ".m4-version.json"), meta, 0o600); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var routine *controlledger.Routine
	if req.Routine {
		l, ok := openM4Ledger(w)
		if !ok {
			return
		}
		created, err := l.CreateRoutine(req.Name, slug, version, req.Trigger)
		l.Close()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		routine = &created
	}
	response := map[string]any{"skill": slug, "name": req.Name, "version": version}
	if routine != nil {
		response["routine"] = routine
	}
	writeJSON(w, http.StatusCreated, response)
}

func (h *Handler) handleM4RoutineList(w http.ResponseWriter, _ *http.Request) {
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	routines, err := l.ListRoutines()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": routines})
}

func (h *Handler) handleM4RoutineEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	routine, err := l.SetRoutineEnabled(r.PathValue("id"), req.Enabled)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, routine)
}

func (h *Handler) handleM4ConnectorList(w http.ResponseWriter, r *http.Request) {
	connectedCompita := strings.TrimSpace(r.URL.Query().Get("compita"))
	l, ok := openM4Ledger(w)
	if !ok {
		return
	}
	defer l.Close()
	connected, err := l.ListConnectors(connectedCompita)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	byKind := map[string]controlledger.Connector{}
	for _, connector := range connected {
		byKind[connector.Kind] = connector
	}
	out := make([]map[string]any, 0, len(m4Connectors))
	for _, card := range m4Connectors {
		item := map[string]any{
			"id": card.ID, "name": card.Name, "description": card.Description,
			"read_only": card.ReadOnly, "status": card.Status,
		}
		if connector, found := byKind[card.ID]; found {
			item["status"] = connector.Status
			item["configured"] = true
			item["read_only"] = connector.ReadOnly
		} else {
			item["configured"] = false
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"connectors": out})
}

func m4ConnectorConnection(kind, token string) (compute.Connection, bool) {
	token = strings.TrimSpace(token)
	kind = strings.TrimSpace(kind)
	readOnlyArgs := func() []string { return []string{"-y"} }
	switch kind {
	case "github":
		if token == "" {
			return compute.Connection{}, false
		}
		return compute.Connection{
			Command: "npx",
			Args:    append(readOnlyArgs(), "@modelcontextprotocol/server-github"),
			Env:     map[string]string{"GITHUB_PERSONAL_ACCESS_TOKEN": token},
		}, true
	default:
		return compute.Connection{}, false
	}
}

func (h *Handler) handleM4ConnectorConfigure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ReadOnly bool   `json:"read_only"`
		Token    string `json:"token"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	compitaID := r.PathValue("id")
	kind := r.PathValue("kind")
	if !req.ReadOnly {
		writeJSONError(w, http.StatusBadRequest, "guided connectors are read-only; read_only must be true")
		return
	}
	p, _, err := h.findCompita(compitaID)
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	connection, ok := m4ConnectorConnection(kind, req.Token)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "unsupported connector or missing token")
		return
	}
	if err := h.computeStore().SetConnection(p.ID, kind, connection); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	configJSON, _ := json.Marshal(map[string]any{
		"read_only": req.ReadOnly,
		"env_keys":  sortedConnectionEnvKeys(connection),
	})
	l, okLedger := openM4Ledger(w)
	if !okLedger {
		return
	}
	defer l.Close()
	connector, err := l.UpsertConnector(p.ID, kind, req.ReadOnly, string(configJSON))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, connector)
}

func sortedConnectionEnvKeys(connection compute.Connection) []string {
	keys := make([]string, 0, len(connection.Env))
	for key := range connection.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func probeLocalProvider(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}

const m4OllamaURL = "http://127.0.0.1:11434"

// ollamaFirstReply confirms the model is installed and answers a tiny prompt.
func ollamaFirstReply(ctx context.Context, model string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"model": model, "prompt": "Reply with the single word: ready", "stream": false,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m4OllamaURL+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errors.New("Ollama is not reachable")
	}
	defer resp.Body.Close()
	var out struct {
		Response string `json:"response"`
		Error    string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != http.StatusOK {
		if out.Error == "" {
			out.Error = fmt.Sprintf("Ollama returned status %d", resp.StatusCode)
		}
		return "", errors.New(out.Error)
	}
	reply := strings.TrimSpace(out.Response)
	if reply == "" {
		return "", errors.New("model returned an empty reply")
	}
	return reply, nil
}

func (h *Handler) handleM4Onboarding(w http.ResponseWriter, r *http.Request) {
	roster := modelservice.ListRoster(nil)
	freeProviders := make([]map[string]any, 0)
	for _, item := range roster {
		if item.AnonymousAutomation {
			freeProviders = append(freeProviders, map[string]any{
				"id": item.ID, "name": item.DisplayName, "status": "available",
			})
		}
	}
	sort.Slice(freeProviders, func(i, j int) bool {
		return fmt.Sprint(freeProviders[i]["name"]) < fmt.Sprint(freeProviders[j]["name"])
	})
	local := make([]map[string]any, 0)
	if probeLocalProvider(r.Context(), "http://127.0.0.1:11434/api/tags") {
		local = append(local, map[string]any{"id": "ollama", "name": "Ollama", "endpoint": "http://127.0.0.1:11434"})
	}
	if probeLocalProvider(r.Context(), "http://127.0.0.1:1234/v1/models") {
		local = append(local, map[string]any{"id": "lmstudio", "name": "LM Studio", "endpoint": "http://127.0.0.1:1234/v1"})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"free_providers":  freeProviders,
		"local_providers": local,
		"extension_plan":  "optional",
	})
}

func (h *Handler) handleM4OnboardingVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	target := strings.TrimSpace(req.Target)
	if strings.HasPrefix(target, "ollama:") {
		model := strings.TrimPrefix(target, "ollama:")
		if model == "" {
			writeJSONError(w, http.StatusBadRequest, "model is required")
			return
		}
		reply, err := ollamaFirstReply(r.Context(), model)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"verified": true, "target": target, "reply": reply})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verified": false, "target": target, "reply": ""})
}
