package maintenance

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	home := t.TempDir()
	restoreHome := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "workspace"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"agents":{"defaults":{"model":"test/model"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "workspace", "note.txt"), []byte("round-trip"), 0o600); err != nil {
		t.Fatal(err)
	}

	archive, err := CreateBackup(home, "")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	if archive.Path == "" || archive.SHA256 == "" || archive.Bytes == 0 {
		t.Fatalf("backup result = %+v, want path, SHA-256 and byte count", archive)
	}
	if _, err := os.Stat(archive.Path); err != nil {
		t.Fatalf("backup archive: %v", err)
	}

	restored, err := RestoreBackup(restoreHome, archive.Path)
	if err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if restored.Files < 2 {
		t.Fatalf("restored files = %d, want at least 2", restored.Files)
	}
	if got, err := os.ReadFile(filepath.Join(restoreHome, "workspace", "note.txt")); err != nil || string(got) != "round-trip" {
		t.Fatalf("restored note = %q, err = %v", got, err)
	}
}

func TestRestoreRejectsArchivePathTraversal(t *testing.T) {
	dest := t.TempDir()
	archivePath := filepath.Join(t.TempDir(), "malicious.zip")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create("../escaped.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte("escape")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := RestoreBackup(dest, archivePath); err == nil {
		t.Fatal("RestoreBackup accepted archive path traversal")
	}
	if _, err := os.Stat(filepath.Join(dest, "..", "escaped.txt")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped the restore destination: %v", err)
	}
}

func TestDiagnosticsPreviewRedactsSecrets(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"api_key":"sk-live-secret","workspace":"workspace"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".security.yml"), []byte("openai:\n  api_token: super-secret\napi_keys:\n  - tvly-1234567890abcdefghijkl\n  - gsk_live1234567890\nbot_token = \"123456:ABCDEF\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "env.json"), []byte(`{"env":["GEMINI_API_KEY=AIza1234567890abcdefghijklmnop"]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, err := PreviewDiagnostics(home)
	if err != nil {
		t.Fatalf("PreviewDiagnostics: %v", err)
	}
	joined := previewPreviewText(preview)
	if strings.Contains(joined, "sk-live-secret") || strings.Contains(joined, "super-secret") {
		t.Fatalf("diagnostics preview leaked secrets: %s", joined)
	}
	for _, secret := range []string{
		"tvly-1234567890abcdefghijkl",
		"gsk_live1234567890",
		"123456:ABCDEF",
		"AIza1234567890abcdefghijklmnop",
	} {
		if strings.Contains(joined, secret) {
			t.Fatalf("diagnostics preview leaked provider secret %q: %s", secret, joined)
		}
	}
	if !strings.Contains(joined, "[REDACTED]") {
		t.Fatalf("diagnostics preview = %q, want explicit redaction", joined)
	}
}

func TestDeleteOwnedDataLeavesUnownedFilesAlone(t *testing.T) {
	home := t.TempDir()
	unownedDir := t.TempDir()
	unowned := filepath.Join(unownedDir, "keep.txt")
	if err := os.WriteFile(unowned, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := DeleteOwnedData(home); err != nil {
		t.Fatalf("DeleteOwnedData: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("owned config still exists: %v", err)
	}
	if got, err := os.ReadFile(unowned); err != nil || string(got) != "keep" {
		t.Fatalf("unowned file changed: %q, err = %v", got, err)
	}
}

func TestDeleteOwnedDataRefusesWorkingDirectoryAndUnmarkedDirectory(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteOwnedData(cwd); err == nil {
		t.Fatal("DeleteOwnedData accepted the process working directory")
	}

	unmarked := t.TempDir()
	if err := os.WriteFile(filepath.Join(unmarked, "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DeleteOwnedData(unmarked); err == nil {
		t.Fatal("DeleteOwnedData accepted an unmarked directory")
	}
	if got, err := os.ReadFile(filepath.Join(unmarked, "keep.txt")); err != nil || string(got) != "keep" {
		t.Fatalf("unmarked directory changed: %q, err = %v", got, err)
	}
}

func previewPreviewText(preview *DiagnosticsPreview) string {
	var b bytes.Buffer
	for _, file := range preview.Files {
		b.WriteString(file.Path)
		b.WriteByte('\n')
		b.WriteString(file.Preview)
		b.WriteByte('\n')
	}
	return b.String()
}
