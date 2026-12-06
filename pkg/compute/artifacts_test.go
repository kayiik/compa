package compute

import (
	"os"
	"path/filepath"
	"testing"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
)

func TestSnapshotArtifactsAttestsRevisionsAndSkipsSymlinks(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "compitas", "ana", "workspace")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "report.txt")
	if err := os.WriteFile(file, []byte("version one"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(root, "escape.txt"))

	if err := SnapshotArtifacts(home, "ana"); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotArtifacts(home, "ana"); err != nil {
		t.Fatal(err)
	}
	control, err := controlledger.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	artifacts, err := control.ListArtifacts("ana")
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("artifacts = %+v, want only report.txt", artifacts)
	}
	if artifacts[0].Path != "report.txt" || artifacts[0].Revision != 1 ||
		artifacts[0].Preview != "version one" {
		t.Fatalf("artifact = %+v", artifacts[0])
	}

	if err := os.WriteFile(file, []byte("version two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SnapshotArtifacts(home, "ana"); err != nil {
		t.Fatal(err)
	}
	artifacts, err = control.ListArtifacts("ana")
	if err != nil {
		t.Fatal(err)
	}
	var latestRevision int
	for _, a := range artifacts {
		if a.Path == "report.txt" && a.Revision > latestRevision {
			latestRevision = a.Revision
		}
	}
	if latestRevision != 2 {
		t.Fatalf("latest revision = %d, want 2", latestRevision)
	}
}
