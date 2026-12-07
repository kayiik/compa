// Package maintenance owns backup, restore, diagnostics and delete-data
// operations for the Compa-owned data directory.
package maintenance

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	maxDiagnosticFileBytes  = 1 << 20
	maxDiagnosticPreview    = 64 << 10
	maxRestoreFileBytes     = 512 << 20
	maxDiagnosticFiles      = 64
	maxDiagnosticTotalBytes = 2 << 20
)

type BackupResult struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Files  int    `json:"files"`
}

type RestoreResult struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

type DiagnosticFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Preview  string `json:"preview"`
	Redacted bool   `json:"redacted"`
}

type DiagnosticsPreview struct {
	Files []DiagnosticFile `json:"files"`
	Bytes int64            `json:"bytes"`
}

var volatileDirectoryNames = map[string]bool{
	".git": true, ".cache": true, "cache": true, "tmp": true,
	"runtime": true, "node_modules": true, "target": true, "dist": true,
}

var diagnosticExtensions = map[string]bool{
	".conf": true, ".env": true, ".ini": true, ".json": true, ".jsonc": true,
	".log": true, ".text": true, ".toml": true, ".txt": true, ".yaml": true,
	".yml": true,
}

var bearerOrKeyPattern = regexp.MustCompile(`(?i)\b(Bearer\s+\S+|sk-[A-Za-z0-9_-]{8,}|gsk_[A-Za-z0-9_-]{8,}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AIza[A-Za-z0-9_-]{20,}|tvly-[A-Za-z0-9_-]{8,}|pplx-[A-Za-z0-9_-]{8,}|xox[baprs]-[A-Za-z0-9-]{8,}|BSA[A-Za-z0-9_-]{8,})`)

// CreateBackup writes a ZIP containing owned Compa data. It excludes volatile
// directories and symlinks, never follows data outside the home.
func CreateBackup(home, destination string) (*BackupResult, error) {
	homeAbs, err := cleanExistingDirectory(home)
	if err != nil {
		return nil, err
	}

	destination, err = backupDestination(destination)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}
	if _, err := os.Lstat(destination); err == nil {
		if info, err := os.Lstat(destination); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("backup destination may not be a symlink")
		}
	}

	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create backup archive: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = file.Close()
		}
	}()

	zipWriter := zip.NewWriter(file)
	files := 0
	var archivedBytes int64
	destinationAbs, err := filepath.Abs(destination)
	if err != nil {
		_ = zipWriter.Close()
		_ = file.Close()
		closed = true
		return nil, err
	}

	err = filepath.WalkDir(homeAbs, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == homeAbs {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		name := entry.Name()
		if entry.IsDir() && volatileDirectoryNames[strings.ToLower(name)] {
			return filepath.SkipDir
		}
		relative, err := filepath.Rel(homeAbs, current)
		if err != nil {
			return err
		}
		if destinationAbs != "" {
			relDest, relErr := filepath.Rel(homeAbs, destinationAbs)
			if relErr == nil && relDest != "." &&
				(relative == relDest || strings.HasPrefix(relative, relDest+string(filepath.Separator))) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if entry.IsDir() {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		input, err := os.Open(current)
		if err != nil {
			return err
		}

		header := &zip.FileHeader{
			Name:     filepath.ToSlash(relative),
			Method:   zip.Deflate,
			Modified: info.ModTime(),
		}
		header.SetMode(0o600)
		output, err := zipWriter.CreateHeader(header)
		if err != nil {
			_ = input.Close()
			return err
		}
		written, err := io.Copy(output, input)
		closeErr := input.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		files++
		archivedBytes += written
		return nil
	})
	if err != nil {
		_ = zipWriter.Close()
		_ = file.Close()
		closed = true
		return nil, fmt.Errorf("create backup: %w", err)
	}
	if err := zipWriter.Close(); err != nil {
		_ = file.Close()
		closed = true
		return nil, fmt.Errorf("close backup archive: %w", err)
	}
	if err := file.Close(); err != nil {
		closed = true
		return nil, fmt.Errorf("close backup file: %w", err)
	}
	closed = true
	if err := os.Chmod(destination, 0o600); err != nil {
		return nil, fmt.Errorf("secure backup archive: %w", err)
	}

	sum, err := sha256File(destination)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(destination)
	if err != nil {
		return nil, err
	}
	return &BackupResult{Path: destination, SHA256: sum, Bytes: info.Size(), Files: files}, nil
}

func backupDestination(destination string) (string, error) {
	if strings.TrimSpace(destination) == "" {
		file, err := os.CreateTemp("", "compa-backup-*.zip")
		if err != nil {
			return "", fmt.Errorf("create temporary backup: %w", err)
		}
		name := file.Name()
		if err := file.Close(); err != nil {
			return "", err
		}
		if err := os.Chmod(name, 0o600); err != nil {
			return "", err
		}
		return name, nil
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err == nil && info.IsDir() {
		name := fmt.Sprintf("compa-backup-%s.zip", time.Now().UTC().Format("20060102T150405Z"))
		absolute = filepath.Join(absolute, name)
	}
	return absolute, nil
}

func cleanExistingDirectory(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("Compa home is empty")
	}
	absolute, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("Compa home may not be a symlink")
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Compa home is not a directory")
	}
	return absolute, nil
}

func sha256File(name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// RestoreBackup restores only regular files and directories, rejecting archive
// paths outside destination and never following symlinks.
func RestoreBackup(destination, archivePath string) (*RestoreResult, error) {
	destination = strings.TrimSpace(destination)
	if destination == "" {
		return nil, fmt.Errorf("restore destination is empty")
	}
	absoluteDestination, err := filepath.Abs(destination)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absoluteDestination, 0o700); err != nil {
		return nil, fmt.Errorf("create restore destination: %w", err)
	}
	rootInfo, err := os.Lstat(absoluteDestination)
	if err != nil {
		return nil, err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("restore destination may not be a symlink")
	}

	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open restore archive: %w", err)
	}
	defer reader.Close()

	// Validate every entry and force ZIP CRC checks before touching the
	// restore destination, so a corrupt or malformed archive cannot leave a
	// partially written home.
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if name == "" || strings.ContainsRune(name, 0) || path.IsAbs(name) {
			return nil, fmt.Errorf("restore archive contains unsafe path %q", entry.Name)
		}
		clean := path.Clean(name)
		if clean == "." {
			continue
		}
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("restore archive contains path traversal %q", entry.Name)
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("restore archive contains symlink %q", entry.Name)
		}
		if entry.UncompressedSize64 > maxRestoreFileBytes {
			return nil, fmt.Errorf("restore file %q exceeds 512 MiB", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		input, err := entry.Open()
		if err != nil {
			return nil, fmt.Errorf("validate restore archive entry %q: %w", entry.Name, err)
		}
		_, copyErr := io.Copy(io.Discard, io.LimitReader(input, maxRestoreFileBytes+1))
		closeErr := input.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("validate restore archive entry %q: %w", entry.Name, copyErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("validate restore archive entry %q: %w", entry.Name, closeErr)
		}
	}

	files := 0
	var restoredBytes int64
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if name == "" || strings.ContainsRune(name, 0) || path.IsAbs(name) {
			return nil, fmt.Errorf("restore archive contains unsafe path %q", entry.Name)
		}
		clean := path.Clean(name)
		if clean == "." {
			continue
		}
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("restore archive contains path traversal %q", entry.Name)
		}

		target := filepath.Join(absoluteDestination, filepath.FromSlash(clean))
		relative, err := filepath.Rel(absoluteDestination, target)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("restore archive path escapes destination: %q", entry.Name)
		}
		if err := rejectSymlinkComponents(absoluteDestination, target); err != nil {
			return nil, err
		}

		mode := entry.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("restore archive contains symlink %q", entry.Name)
		}
		if entry.FileInfo().IsDir() || strings.HasSuffix(clean, "/") {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return nil, err
			}
			continue
		}
		if entry.UncompressedSize64 > maxRestoreFileBytes {
			return nil, fmt.Errorf("restore file %q exceeds 512 MiB", entry.Name)
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil, err
		}
		input, err := entry.Open()
		if err != nil {
			return nil, err
		}
		output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			_ = input.Close()
			return nil, err
		}
		written, copyErr := io.Copy(output, io.LimitReader(input, maxRestoreFileBytes+1))
		inputCloseErr := input.Close()
		outputCloseErr := output.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if inputCloseErr != nil {
			return nil, inputCloseErr
		}
		if outputCloseErr != nil {
			return nil, outputCloseErr
		}
		if written > maxRestoreFileBytes {
			_ = os.Remove(target)
			return nil, fmt.Errorf("restore file %q exceeds 512 MiB", entry.Name)
		}
		files++
		restoredBytes += written
	}
	return &RestoreResult{Files: files, Bytes: restoredBytes}, nil
}

func rejectSymlinkComponents(root, target string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return err
	}
	current := rootAbs
	parts := strings.Split(relative, string(filepath.Separator))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("restore path crosses symlink %q", current)
		}
	}
	return nil
}

func allowedDiagnosticPath(relative string) bool {
	relative = strings.ToLower(filepath.ToSlash(strings.TrimSpace(relative)))
	switch relative {
	case "config.json", "config.yaml", "config.yml", ".security.yml",
		"launcher-config.json", "compa.log", "launcher.log", "gateway.log":
		return true
	}
	if strings.HasPrefix(relative, "logs/") {
		extension := strings.ToLower(filepath.Ext(relative))
		return extension == ".log" || extension == ".txt" ||
			extension == ".json" || extension == ".yaml" || extension == ".yml"
	}
	return false
}

// PreviewDiagnostics returns bounded, redacted text previews for likely
// diagnostic and configuration files under the Compa home.
func PreviewDiagnostics(home string) (*DiagnosticsPreview, error) {
	homeAbs, err := cleanExistingDirectory(home)
	if err != nil {
		return nil, err
	}
	files := make([]DiagnosticFile, 0)
	var total int64
	err = filepath.WalkDir(homeAbs, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		relative, relErr := filepath.Rel(homeAbs, current)
		if relErr != nil {
			return relErr
		}
		relative = filepath.ToSlash(relative)
		firstSegment := strings.SplitN(relative, "/", 2)[0]
		if entry.IsDir() &&
			(strings.EqualFold(firstSegment, "workspace") ||
				strings.EqualFold(firstSegment, "sessions")) {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			if current != homeAbs && volatileDirectoryNames[strings.ToLower(entry.Name())] {
				return filepath.SkipDir
			}
			return nil
		}
		if !allowedDiagnosticPath(relative) {
			return nil
		}
		if len(files) >= maxDiagnosticFiles || total >= maxDiagnosticTotalBytes {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > maxDiagnosticFileBytes {
			return nil
		}
		if info.Size() > maxDiagnosticTotalBytes-total {
			return nil
		}
		nameLower := strings.ToLower(entry.Name())
		extension := strings.ToLower(filepath.Ext(nameLower))
		if !diagnosticExtensions[extension] && nameLower != ".security.yml" &&
			nameLower != "config.json" && nameLower != "config.yaml" {
			return nil
		}
		file, err := os.Open(current)
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxDiagnosticPreview+1))
		closeErr := file.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		truncated := len(data) > maxDiagnosticPreview
		if truncated {
			data = data[:maxDiagnosticPreview]
		}
		preview, redacted := redactDiagnosticBytes(entry.Name(), data)
		if truncated {
			preview += "\n[TRUNCATED]"
		}
		files = append(files, DiagnosticFile{
			Path: filepath.ToSlash(relative), Size: info.Size(), Preview: preview, Redacted: redacted,
		})
		total += info.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return &DiagnosticsPreview{Files: files, Bytes: total}, nil
}

func redactDiagnosticBytes(name string, data []byte) (string, bool) {
	original := string(data)
	trimmed := strings.TrimSpace(original)
	if strings.EqualFold(filepath.Ext(name), ".json") ||
		strings.EqualFold(filepath.Ext(name), ".jsonc") {
		var value any
		if json.Unmarshal([]byte(trimmed), &value) == nil {
			redacted := false
			redactJSONValue(value, &redacted)
			encoded, err := json.MarshalIndent(value, "", "  ")
			if err == nil {
				return string(encoded), redacted
			}
		}
	}

	lines := strings.Split(original, "\n")
	redacted := false
	secretContainerIndent := -1
	secretBlockIndent := -1
	for i, line := range lines {
		key, restIndex := diagnosticKeyLine(line)
		indent := leadingWhitespaceCount(line)
		trimmed := strings.TrimSpace(line)

		if secretBlockIndent >= 0 {
			if key != "" && indent <= secretBlockIndent {
				secretBlockIndent = -1
			} else if indent > secretBlockIndent && trimmed != "" {
				lines[i] = leadingWhitespacePrefix(line) + "[REDACTED]"
				redacted = true
				continue
			}
		}

		if secretContainerIndent >= 0 {
			if key != "" && indent <= secretContainerIndent {
				secretContainerIndent = -1
			} else if strings.HasPrefix(trimmed, "-") ||
				(indent > secretContainerIndent && trimmed != "") {
				lines[i] = leadingWhitespacePrefix(line) + "- [REDACTED]"
				redacted = true
				continue
			}
		}
		if key != "" && secretKeyName(key) {
			value := strings.TrimSpace(line[restIndex:])
			if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
				secretBlockIndent = indent
				redacted = true
				continue
			}
			if value == "" {
				secretContainerIndent = indent
				lines[i] = line
			} else {
				lines[i] = line[:restIndex] + "[REDACTED]"
			}
			redacted = true
			continue
		}
		lines[i] = bearerOrKeyPattern.ReplaceAllStringFunc(lines[i], func(match string) string {
			redacted = true
			return "[REDACTED]"
		})
	}
	return strings.Join(lines, "\n"), redacted
}

func diagnosticKeyLine(line string) (string, int) {
	colon := strings.Index(line, ":")
	equals := strings.Index(line, "=")
	index := -1
	separatorLength := 0
	if colon >= 0 && (equals < 0 || colon < equals) {
		index, separatorLength = colon, 1
	} else if equals >= 0 {
		index, separatorLength = equals, 1
	}
	if index < 0 {
		return "", 0
	}
	key := strings.Trim(strings.TrimSpace(line[:index]), `"'[]{} ,-`)
	if key == "" {
		return "", 0
	}
	return key, index + separatorLength
}

func leadingWhitespaceCount(line string) int {
	count := 0
	for _, char := range line {
		if char == ' ' {
			count++
			continue
		}
		if char == '\t' {
			count += 2
			continue
		}
		break
	}
	return count
}

func leadingWhitespacePrefix(line string) string {
	index := 0
	for index < len(line) {
		if line[index] == ' ' || line[index] == '\t' {
			index++
			continue
		}
		break
	}
	return line[:index]
}

func secretKeyName(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(key)
	fields := strings.Fields(key)
	if len(fields) == 0 {
		return false
	}
	last := fields[len(fields)-1]
	if last == "authorization" || last == "credential" || last == "credentials" ||
		last == "password" || last == "passphrase" || last == "secret" ||
		last == "token" || last == "key" || last == "keys" || last == "private" {
		return true
	}
	return strings.Contains(key, "api key") || strings.HasSuffix(key, " api_key") ||
		strings.HasSuffix(key, " token") || strings.HasSuffix(key, " secret")
}

func redactJSONValue(value any, changed *bool) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if secretKeyName(key) {
				item[key] = "[REDACTED]"
				*changed = true
				continue
			}
			if text, ok := child.(string); ok {
				replaced := redactSecretString(text)
				if replaced != text {
					item[key] = replaced
					*changed = true
				}
				continue
			}
			redactJSONValue(child, changed)
		}
	case []any:
		for index, child := range item {
			if text, ok := child.(string); ok {
				replaced := redactSecretString(text)
				if replaced != text {
					item[index] = replaced
					*changed = true
				}
				continue
			}
			redactJSONValue(child, changed)
		}
	}
}

func redactSecretString(text string) string {
	return bearerOrKeyPattern.ReplaceAllString(text, "[REDACTED]")
}

// CreateDiagnosticsBundle writes a ZIP whose entries contain only the bounded
// redacted preview, plus a manifest, never the source files.
func CreateDiagnosticsBundle(home, destination string) (*BackupResult, error) {
	preview, err := PreviewDiagnostics(home)
	if err != nil {
		return nil, err
	}
	destination, err = backupDestination(destination)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	writer := zip.NewWriter(file)
	manifest, err := json.MarshalIndent(preview, "", "  ")
	if err != nil {
		_ = writer.Close()
		_ = file.Close()
		return nil, err
	}
	entries := map[string][]byte{"manifest.json": manifest}
	for _, diagnostic := range preview.Files {
		entries["diagnostics/"+diagnostic.Path+".txt"] = []byte(diagnostic.Preview)
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	files := 0
	var bytes int64
	for _, name := range names {
		output, err := writer.CreateHeader(&zip.FileHeader{
			Name: name, Method: zip.Deflate, Modified: time.Now().UTC(),
		})
		if err != nil {
			_ = writer.Close()
			_ = file.Close()
			return nil, err
		}
		data := entries[name]
		written, err := output.Write(data)
		if err != nil {
			_ = writer.Close()
			_ = file.Close()
			return nil, err
		}
		files++
		bytes += int64(written)
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	if err := os.Chmod(destination, 0o600); err != nil {
		return nil, err
	}
	sum, err := sha256File(destination)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(destination)
	if err != nil {
		return nil, err
	}
	return &BackupResult{Path: destination, SHA256: sum, Bytes: info.Size(), Files: files}, nil
}

// DeleteOwnedData removes entries below the Compa home. It never follows
// symlinks and does not remove paths outside it.
func DeleteOwnedData(home string) error {
	homeRaw := strings.TrimSpace(home)
	if homeRaw == "" {
		return fmt.Errorf("refusing to delete an empty Compa home")
	}
	homeAbs, err := filepath.Abs(homeRaw)
	if err != nil {
		return err
	}
	homeAbs = filepath.Clean(homeAbs)
	if cwd, cwdErr := os.Getwd(); cwdErr == nil && homeAbs == filepath.Clean(cwd) {
		return fmt.Errorf("refusing to delete the process working directory")
	}
	root := filepath.Clean(filepath.VolumeName(homeAbs) + string(filepath.Separator))
	if homeAbs == root {
		return fmt.Errorf("refusing to delete a filesystem root")
	}
	if homeAbs == filepath.Clean(string(filepath.Separator)) {
		return fmt.Errorf("refusing to delete a filesystem root")
	}
	if userHome, userErr := os.UserHomeDir(); userErr == nil &&
		homeAbs == filepath.Clean(userHome) {
		return fmt.Errorf("refusing to delete the user's home directory")
	}
	info, err := os.Lstat(homeAbs)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("Compa home may not be a symlink")
	}
	if !info.IsDir() {
		return fmt.Errorf("Compa home is not a directory")
	}
	markers := []string{
		"config.json", ".security.yml", "launcher-config.json",
		"workspace", "sessions", "modules", "auth",
	}
	marked := false
	for _, marker := range markers {
		if _, markerErr := os.Lstat(filepath.Join(homeAbs, marker)); markerErr == nil {
			marked = true
			break
		}
	}
	if !marked {
		return fmt.Errorf("refusing to delete directory %q without a Compa data marker", homeAbs)
	}
	entries, err := os.ReadDir(homeAbs)
	if err != nil {
		return err
	}
	failures := make([]string, 0)
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(homeAbs, entry.Name())); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", entry.Name(), err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("could not delete all owned data: %s", strings.Join(failures, "; "))
	}
	return nil
}
