package internal_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestM6FullAutomatedGateIsDeclared(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}

	ci, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	ciText := string(ci)
	for _, required := range []string{
		"go test -p 1 -race ./...",
		"pnpm run test:uat",
		"desktop-chromium",
		"mobile-chromium",
		"COMPA_TEST_IMAGE=1",
	} {
		if !strings.Contains(ciText, required) {
			t.Errorf("M6 CI gate is missing %q", required)
		}
	}

	playwrightConfig, err := os.ReadFile(filepath.Join(root, "web", "frontend", "playwright.uat.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	playwrightText := string(playwrightConfig)
	if !strings.Contains(playwrightText, "desktop-chromium") ||
		!strings.Contains(playwrightText, "mobile-chromium") {
		t.Error("M6 Playwright gate must cover desktop and mobile projects")
	}

	dockerTest, err := os.ReadFile(filepath.Join(root, "docker", "image_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dockerTest), "COMPA_TEST_IMAGE") {
		t.Error("M6 Docker gate must run the release image smoke test")
	}
}
