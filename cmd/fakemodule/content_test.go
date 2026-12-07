package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/compa/pkg/modproto"
)

// The public UAT install must supply exactly the content the executable declares.
// Missing or reworded Markdown is rightly refused by the real module host.
func TestPublicUATBundleMatchesDeclaredContent(t *testing.T) {
	check := func(id, path, digest string) {
		t.Helper()
		t.Run(id, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join("..", "..", "web", "frontend", "tests", "uat", "fake-module", filepath.FromSlash(path)))
			if err != nil {
				t.Fatal(err)
			}
			if got := modproto.DigestSHA256(content); got != digest {
				t.Fatalf("public fixture %s digest = %s, want %s", path, got, digest)
			}
		})
	}
	d := descriptor()
	for _, overlay := range d.AgentOverlays {
		check(overlay.ID, overlay.Path, overlay.Digest)
	}
	for _, skill := range d.Skills {
		check(skill.ID, skill.Path, skill.Digest)
	}
}
