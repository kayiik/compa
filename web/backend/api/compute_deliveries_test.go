package api

import (
	"encoding/json"
	"net/http"
	"testing"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
	"github.com/kayiik/compa/pkg/config"
)

func TestCompitaDeliveryFIFOHTTPContract(t *testing.T) {
	mux := computeMux(t)
	computeCall(mux, "PUT", "/api/compute/enabled", `{"enabled":true}`)
	rec := computeCall(mux, "POST", "/api/compitas", `{"name":"Ana","compute_id":"this-computer","isolation":"shared"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add Compita = %d: %s", rec.Code, rec.Body)
	}

	rec = computeCall(mux, "POST", "/api/compitas/ana/deliveries",
		`{"payload":"first","idempotency_key":"one"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("enqueue = %d: %s", rec.Code, rec.Body)
	}
	var first deliveryView
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if first.DeliveryID == "" || first.Revision != 1 || first.State != "queued" {
		t.Fatalf("first delivery = %+v", first)
	}

	rec = computeCall(mux, "POST", "/api/compitas/ana/deliveries",
		`{"payload":"first","idempotency_key":"one"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("idempotent replay = %d: %s", rec.Code, rec.Body)
	}
	var replay deliveryView
	if err := json.Unmarshal(rec.Body.Bytes(), &replay); err != nil {
		t.Fatal(err)
	}
	if replay.DeliveryID != first.DeliveryID {
		t.Fatalf("replay ID = %q, want %q", replay.DeliveryID, first.DeliveryID)
	}

	rec = computeCall(mux, "POST", "/api/compitas/ana/deliveries",
		`{"payload":"changed","idempotency_key":"one"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("changed payload = %d, want 409", rec.Code)
	}

	rec = computeCall(mux, "POST",
		"/api/compitas/ana/deliveries/"+first.DeliveryID+"/edit",
		`{"payload":"edited","revision":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit = %d: %s", rec.Code, rec.Body)
	}
	var edited deliveryView
	if err := json.Unmarshal(rec.Body.Bytes(), &edited); err != nil {
		t.Fatal(err)
	}
	if edited.Revision != 2 || edited.Payload != "edited" {
		t.Fatalf("edited delivery = %+v", edited)
	}

	rec = computeCall(mux, "POST",
		"/api/compitas/ana/deliveries/"+first.DeliveryID+"/cancel",
		`{"revision":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d: %s", rec.Code, rec.Body)
	}
	var canceled deliveryView
	if err := json.Unmarshal(rec.Body.Bytes(), &canceled); err != nil {
		t.Fatal(err)
	}
	if canceled.State != "canceled" {
		t.Fatalf("canceled state = %q", canceled.State)
	}

	rec = computeCall(mux, "POST", "/api/compitas/ana/deliveries/pause", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pause = %d: %s", rec.Code, rec.Body)
	}
	l, err := controlledger.Open(config.GetHome())
	if err != nil {
		t.Fatal(err)
	}
	paused, err := l.IsPaused("ana")
	l.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !paused {
		t.Fatal("pause did not persist")
	}

	rec = computeCall(mux, "POST", "/api/compitas/ana/deliveries/resume", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resume = %d: %s", rec.Code, rec.Body)
	}
}
