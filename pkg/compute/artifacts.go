package compute

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
)

const maxArtifactPreview = 256 << 10

// SnapshotArtifacts records actual regular files under a Compita's workspace.
// Symlinks, directories and paths outside the workspace are never attested.
func SnapshotArtifacts(home, compitaID string) error {
	if !validID(compitaID) {
		return ErrNotFound
	}
	root := filepath.Join(home, "compitas", compitaID, "workspace")
	info, err := os.Stat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	control, err := controlledger.Open(home)
	if err != nil {
		return err
	}
	defer control.Close()
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." || filepath.IsAbs(rel) ||
			rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil
		}
		rel = filepath.ToSlash(rel)
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		hasher := sha256.New()
		size, err := io.Copy(hasher, f)
		_ = f.Close()
		if err != nil {
			return nil
		}
		digest := hex.EncodeToString(hasher.Sum(nil))
		preview := ""
		if size <= maxArtifactPreview {
			if raw, err := os.ReadFile(path); err == nil && utf8.Valid(raw) {
				preview = string(raw)
			}
		}
		_, _ = control.RecordArtifact(compitaID, rel, digest, size, preview)
		return nil
	})
}
