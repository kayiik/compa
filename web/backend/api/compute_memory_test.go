package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/compa/pkg/config"
)

func TestMemoryForgetContract(t *testing.T) {
	mux := computeMux(t)
	computeCall(mux, "PUT", "/api/compute/enabled", `{"enabled":true}`)
	computeCall(mux, "POST", "/api/compitas", `{"name":"Ana","compute_id":"this-computer","isolation":"shared"}`)

	if rec := computeCall(mux, "POST", "/api/memory", `{"scope":"compita:ana","fact":"likes tea","provenance":"chat"}`); rec.Code != http.StatusCreated {
		t.Fatalf("remember = %d %s", rec.Code, rec.Body)
	}
	if rec := computeCall(mux, "POST", "/api/memory", `{"fact":" "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty fact = %d, want 400", rec.Code)
	}
	if rec := computeCall(mux, "POST", "/api/memory/forget/999?scope=compita:ana", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("forget unknown id = %d, want 404", rec.Code)
	}

	memDir := filepath.Join(config.GetHome(), "compitas", "ana", "workspace", "memory")
	if err := os.MkdirAll(memDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(memDir, "MEMORY.md"), []byte("tea"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := computeCall(mux, "POST", "/api/memory/forget-all?scope=compita:ana", ""); rec.Code != http.StatusOK {
		t.Fatalf("forget-all = %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(memDir); !os.IsNotExist(err) {
		t.Fatalf("the Compita's file memory remained: %v", err)
	}
	if body := computeCall(mux, "GET", "/api/memory?scope=compita:ana", "").Body.String(); strings.Contains(body, "likes tea") {
		t.Fatalf("ledger memory remained: %s", body)
	}
	if rec := computeCall(mux, "POST", "/api/memory/forget-all?scope=compita:nobody", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("forget-all for an unknown Compita = %d, want 404", rec.Code)
	}
}
