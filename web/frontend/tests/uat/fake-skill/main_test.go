package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/skills"
)

func TestArchiveInstallsThroughTheRealRegistry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/skills/uat-local-skill":
			_ = json.NewEncoder(w).Encode(map[string]any{"slug": "uat-local-skill", "latestVersion": map[string]string{"version": "1.0.0"}})
		case "/api/v1/download":
			if r.URL.Query().Get("slug") != "uat-local-skill" || r.URL.Query().Get("version") != "1.0.0" {
				t.Error("unexpected archive request")
			}
			w.Header().Set("Content-Type", "application/zip")
			if err := writeArchive(w); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	target := filepath.Join(t.TempDir(), "uat-local-skill")
	registry := skills.NewClawHubRegistry(skills.ClawHubConfig{Enabled: true, BaseURL: server.URL})
	result, err := registry.DownloadAndInstall(ctx, "uat-local-skill", "1.0.0", target)
	if err != nil || result.Version != "1.0.0" {
		t.Fatalf("install = %+v, %v", result, err)
	}
	content, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
	if err != nil || !strings.Contains(string(content), "UAT_SKILL_CONTENT") {
		t.Fatalf("installed content = %q, %v", content, err)
	}
}
