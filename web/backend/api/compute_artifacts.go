package api

import (
	"net/http"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
)

type artifactView struct {
	ReceiptID string `json:"receipt_id"`
	CompitaID string `json:"compita_id"`
	Path      string `json:"path"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	Revision  int    `json:"revision"`
	Preview   string `json:"preview,omitempty"`
}

func artifactViewFrom(a controlledger.Artifact) artifactView {
	return artifactView{
		ReceiptID: a.ReceiptID, CompitaID: a.CompitaID, Path: a.Path,
		Digest: a.Digest, Size: a.Size, Revision: a.Revision, Preview: a.Preview,
	}
}

func (h *Handler) registerArtifactRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/compitas/{id}/artifacts", h.handleArtifactList)
	mux.HandleFunc("GET /api/compitas/{id}/artifacts/{receipt_id}", h.handleArtifactGet)
	mux.HandleFunc("GET /api/compitas/{id}/artifacts/{receipt_id}/diff", h.handleArtifactDiff)
}

func (h *Handler) handleArtifactList(w http.ResponseWriter, r *http.Request) {
	p, _, err := h.findCompita(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	l, ok := openControlLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	artifacts, err := l.ListArtifacts(p.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]artifactView, 0, len(artifacts))
	for _, a := range artifacts {
		out = append(out, artifactViewFrom(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": out})
}

func (h *Handler) handleArtifactGet(w http.ResponseWriter, r *http.Request) {
	p, _, err := h.findCompita(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	l, ok := openControlLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	a, err := l.GetArtifact(r.PathValue("receipt_id"))
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "artifact receipt not found")
		return
	}
	if a.CompitaID != p.ID {
		writeJSONError(w, http.StatusForbidden, "artifact belongs to another Compita")
		return
	}
	writeJSON(w, http.StatusOK, artifactViewFrom(a))
}

func (h *Handler) handleArtifactDiff(w http.ResponseWriter, r *http.Request) {
	p, _, err := h.findCompita(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	l, ok := openControlLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	to, err := l.GetArtifact(r.PathValue("receipt_id"))
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "artifact receipt not found")
		return
	}
	if to.CompitaID != p.ID {
		writeJSONError(w, http.StatusForbidden, "artifact belongs to another Compita")
		return
	}
	fromID := r.URL.Query().Get("from")
	var from *controlledger.Artifact
	if fromID != "" {
		a, err := l.GetArtifact(fromID)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, "source artifact receipt not found")
			return
		}
		if a.CompitaID != p.ID || a.Path != to.Path {
			writeJSONError(w, http.StatusConflict, "artifact revisions must share a Compita and path")
			return
		}
		from = &a
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path": to.Path,
		"from": func() any {
			if from == nil {
				return nil
			}
			return artifactViewFrom(*from)
		}(),
		"to":      artifactViewFrom(to),
		"changed": from == nil || from.Digest != to.Digest,
	})
}
