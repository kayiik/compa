package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/compa/pkg/config"
)

func maintenanceRequest(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestMaintenanceAPICreateRestorePreviewAndDelete(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".security.yml"), []byte("api_token: security-live-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := NewHandler(filepath.Join(home, "config.json"))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := maintenanceRequest(t, mux, http.MethodPost, "/api/desktop/backup", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("backup = %d %s", rec.Code, rec.Body.String())
	}
	var backup struct {
		Status string `json:"status"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &backup); err != nil {
		t.Fatal(err)
	}
	if backup.Status != "ok" || backup.Path == "" {
		t.Fatalf("backup response = %+v", backup)
	}

	rec = maintenanceRequest(t, mux, http.MethodPost, "/api/desktop/diagnostics/preview", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("diagnostics preview = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "api-live-secret") || strings.Contains(rec.Body.String(), "security-live-secret") {
		t.Fatalf("diagnostics API leaked secrets: %s", rec.Body.String())
	}

	restoreBody, err := json.Marshal(map[string]string{"archive": backup.Path})
	if err != nil {
		t.Fatal(err)
	}
	rec = maintenanceRequest(t, mux, http.MethodPost, "/api/desktop/restore", string(restoreBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}

	rec = maintenanceRequest(t, mux, http.MethodPost, "/api/desktop/delete-data", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without confirmation = %d %s", rec.Code, rec.Body.String())
	}
	rec = maintenanceRequest(t, mux, http.MethodPost, "/api/desktop/delete-data", `{"confirm":"DELETE"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete with confirmation = %d %s", rec.Code, rec.Body.String())
	}
}
