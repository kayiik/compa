package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
	"github.com/kayiik/compa/pkg/config"
)

type memoryView struct {
	ID         int64  `json:"id"`
	Scope      string `json:"scope"`
	Fact       string `json:"fact"`
	Provenance string `json:"provenance"`
	CreatedAt  string `json:"created_at"`
}

func (h *Handler) registerMemoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory", h.handleMemoryList)
	mux.HandleFunc("POST /api/memory", h.handleMemoryRemember)
	mux.HandleFunc("POST /api/memory/forget/{id}", h.handleMemoryForget)
	mux.HandleFunc("POST /api/memory/forget-all", h.handleMemoryForgetAll)
}

func memoryScope(r *http.Request) string {
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if scope == "" {
		return "shared"
	}
	return scope
}

func openMemoryLedger(w http.ResponseWriter) (*controlledger.Ledger, bool) {
	l, err := controlledger.Open(config.GetHome())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return l, true
}

func (h *Handler) handleMemoryList(w http.ResponseWriter, r *http.Request) {
	l, ok := openMemoryLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	memories, err := l.ListMemories(memoryScope(r))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]memoryView, 0, len(memories))
	for _, m := range memories {
		out = append(out, memoryView{
			ID: m.ID, Scope: m.Scope, Fact: m.Fact, Provenance: m.Provenance,
			CreatedAt: m.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"memories": out})
}

func (h *Handler) handleMemoryRemember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scope      string `json:"scope"`
		Fact       string `json:"fact"`
		Provenance string `json:"provenance"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Scope == "" {
		req.Scope = "shared"
	}
	l, ok := openMemoryLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	m, err := l.Remember(req.Scope, req.Fact, req.Provenance)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, memoryView{
		ID: m.ID, Scope: m.Scope, Fact: m.Fact, Provenance: m.Provenance,
		CreatedAt: m.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
	})
}

func (h *Handler) handleMemoryForget(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid memory id")
		return
	}
	l, ok := openMemoryLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.ForgetMemory(memoryScope(r), id); err != nil {
		if errors.Is(err, controlledger.ErrMemoryNotFound) {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forgotten": id})
}

func (h *Handler) handleMemoryForgetAll(w http.ResponseWriter, r *http.Request) {
	scope := memoryScope(r)
	// A Compita's scope also covers the MEMORY.md and daily notes in its workspace.
	if id, ok := strings.CutPrefix(scope, "compita:"); ok {
		p, _, err := h.findCompita(id)
		if err != nil {
			writeJSONError(w, computeErrorStatus(err), err.Error())
			return
		}
		dir := filepath.Join(config.GetHome(), "compitas", p.ID, "workspace", "memory")
		if err := os.RemoveAll(dir); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	l, ok := openMemoryLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	if err := l.ForgetAllMemories(scope); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forgotten": "all"})
}
