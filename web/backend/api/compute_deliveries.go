package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
	"github.com/kayiik/compa/pkg/config"
)

type deliveryView struct {
	DeliveryID     string `json:"delivery_id"`
	CompitaID      string `json:"compita_id"`
	Payload        string `json:"payload"`
	IdempotencyKey string `json:"idempotency_key"`
	Revision       int    `json:"revision"`
	Generation     int    `json:"generation"`
	State          string `json:"state"`
}

type deliveryEventView struct {
	ID         int64  `json:"id"`
	DeliveryID string `json:"delivery_id,omitempty"`
	CompitaID  string `json:"compita_id,omitempty"`
	AttemptID  string `json:"attempt_id,omitempty"`
	Type       string `json:"type"`
	Payload    string `json:"payload,omitempty"`
	Generation int    `json:"generation"`
	CreatedAt  string `json:"created_at"`
}

func deliveryViewFrom(d controlledger.Delivery) deliveryView {
	return deliveryView{
		DeliveryID: d.DeliveryID, CompitaID: d.CompitaID, Payload: d.Payload,
		IdempotencyKey: d.IdempotencyKey, Revision: d.Revision,
		Generation: d.Generation, State: d.State,
	}
}

func (h *Handler) registerDeliveryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/compitas/{id}/deliveries", h.handleDeliveryEnqueue)
	mux.HandleFunc("GET /api/compitas/{id}/deliveries", h.handleDeliveryList)
	mux.HandleFunc("POST /api/compitas/{id}/deliveries/pause", h.handleDeliveryPause)
	mux.HandleFunc("POST /api/compitas/{id}/deliveries/resume", h.handleDeliveryResume)
	mux.HandleFunc("POST /api/compitas/{id}/deliveries/{delivery_id}/{action}", h.handleDeliveryAction)
}

func openControlLedger(w http.ResponseWriter) (*controlledger.Ledger, bool) {
	l, err := controlledger.Open(config.GetHome())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	return l, true
}

func (h *Handler) handleDeliveryEnqueue(w http.ResponseWriter, r *http.Request) {
	p, _, err := h.findCompita(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	var req struct {
		Payload        string `json:"payload"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Payload = strings.TrimSpace(req.Payload)
	if req.Payload == "" {
		writeJSONError(w, http.StatusBadRequest, "payload is required")
		return
	}
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if req.IdempotencyKey == "" {
		sum := sha256.Sum256([]byte(req.Payload))
		req.IdempotencyKey = "payload:" + hex.EncodeToString(sum[:])
	}
	l, ok := openControlLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	d, err := l.Enqueue(p.ID, req.IdempotencyKey, req.Payload)
	if errors.Is(err, controlledger.ErrConflict) {
		writeJSONError(w, http.StatusConflict, "idempotency key has a different payload")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, deliveryViewFrom(d))
}

func (h *Handler) handleDeliveryList(w http.ResponseWriter, r *http.Request) {
	p, _, err := h.findCompita(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	cursor, _ := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	l, ok := openControlLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	deliveries, events, err := l.ListDeliveries(p.ID, cursor, 100)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	outDeliveries := make([]deliveryView, 0, len(deliveries))
	for _, d := range deliveries {
		outDeliveries = append(outDeliveries, deliveryViewFrom(d))
	}
	outEvents := make([]deliveryEventView, 0, len(events))
	nextCursor := cursor
	for _, event := range events {
		outEvents = append(outEvents, deliveryEventView{
			ID: event.ID, DeliveryID: event.DeliveryID, CompitaID: event.CompitaID,
			AttemptID: event.AttemptID, Type: event.Type, Payload: event.Payload,
			Generation: event.Generation, CreatedAt: event.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
		})
		if event.ID > nextCursor {
			nextCursor = event.ID
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deliveries":  outDeliveries,
		"events":      outEvents,
		"next_cursor": nextCursor,
	})
}

func (h *Handler) handleDeliveryPause(w http.ResponseWriter, r *http.Request) {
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
	if err := l.PauseCompita(p.ID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"compita_id": p.ID, "paused": true})
}

func (h *Handler) handleDeliveryResume(w http.ResponseWriter, r *http.Request) {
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
	if err := l.ResumeCompita(p.ID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"compita_id": p.ID, "paused": false})
}

func (h *Handler) handleDeliveryAction(w http.ResponseWriter, r *http.Request) {
	p, _, err := h.findCompita(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, computeErrorStatus(err), err.Error())
		return
	}
	deliveryID := r.PathValue("delivery_id")
	action := r.PathValue("action")
	l, ok := openControlLedger(w)
	if !ok {
		return
	}
	defer l.Close()
	d, err := l.GetDelivery(deliveryID)
	if err != nil {
		if errors.Is(err, controlledger.ErrNoDelivery) {
			writeJSONError(w, http.StatusNotFound, "delivery not found")
		} else {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if d.CompitaID != p.ID {
		writeJSONError(w, http.StatusForbidden, "delivery belongs to another Compita")
		return
	}
	switch action {
	case "edit":
		var req struct {
			Payload  string `json:"payload"`
			Revision int    `json:"revision"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Payload = strings.TrimSpace(req.Payload)
		if req.Payload == "" {
			writeJSONError(w, http.StatusBadRequest, "payload is required")
			return
		}
		d, err = l.Edit(deliveryID, req.Revision, req.Payload)
	case "cancel":
		var req struct {
			Revision int `json:"revision"`
		}
		_ = decodeJSONBody(r, &req)
		d, err = l.Cancel(deliveryID, req.Revision)
	default:
		writeJSONError(w, http.StatusNotFound, "unknown delivery action")
		return
	}
	if errors.Is(err, controlledger.ErrRevision) {
		writeJSONError(w, http.StatusConflict, "delivery revision is stale")
		return
	}
	if errors.Is(err, controlledger.ErrDeliveryClaimed) {
		writeJSONError(w, http.StatusConflict, "delivery has already been claimed")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, deliveryViewFrom(d))
}
