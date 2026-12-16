package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestReleaseOCILicenseLabels(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^\s*org\.opencontainers\.image\.licenses=(\S+)\s*$`)
	matches := re.FindAllStringSubmatch(string(raw), -1)
	if len(matches) != 3 {
		t.Fatalf("OCI license labels = %d, want 3", len(matches))
	}
	for _, match := range matches {
		if match[1] != "MIT" {
			t.Errorf("OCI license label = %q, want MIT", match[1])
		}
	}
}

func TestPinnedLLMGWModules(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for module, version := range map[string]string{
		"github.com/kayiik/llm-provider-auth": "v0.0.3",
		"github.com/kayiik/llmgw-core":        "v0.0.8",
		"github.com/kayiik/llm-translate":     "v0.0.10",
	} {
		if !strings.Contains(string(raw), module+" "+version) {
			t.Errorf("go.mod must pin %s %s", module, version)
		}
	}
}
