package tauri_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestM5DesktopLayoutAndCoreLicensing(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		"desktop/tauri/package.json",
		"desktop/tauri/src-tauri/Cargo.toml",
		"desktop/tauri/src-tauri/tauri.conf.json",
		"desktop/tauri/src-tauri/build.rs",
		"desktop/tauri/src-tauri/src/main.rs",
		"desktop/tauri/src-tauri/src/lib.rs",
		"desktop/tauri/src-tauri/capabilities/default.json",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Errorf("missing M5 desktop file %s: %v", name, err)
		}
	}

	conf, err := os.ReadFile(filepath.Join(root, "desktop", "tauri", "src-tauri", "tauri.conf.json"))
	if err == nil && !strings.Contains(string(conf), "127.0.0.1:18800") {
		t.Error("Tauri desktop configuration must keep the React UI on the kernel loopback URL")
	}
	if err == nil && (!strings.Contains(string(conf), "binaries/compa") ||
		!strings.Contains(string(conf), "binaries/compa-kernel")) {
		t.Error("Tauri bundle must package the Compa shell and kernel sidecars")
	}

	lib, err := os.ReadFile(filepath.Join(root, "desktop", "tauri", "src-tauri", "src", "lib.rs"))
	if err != nil {
		t.Fatal(err)
	}
	libText := string(lib)
	if !strings.Contains(libText, "-no-browser") ||
		!strings.Contains(libText, "launcher_executable") ||
		!strings.Contains(libText, "COMPA_DESKTOP_AUTH") ||
		!strings.Contains(libText, "DESKTOP_AUTH_HEADER") {
		t.Error("Tauri shell must supervise the Compa launcher with loopback desktop auth")
	}
	if strings.Contains(libText, `.arg("gateway")`) {
		t.Error("Tauri must not supervise compa-kernel directly; it must supervise the Compa web shell")
	}

	dependencies := exec.Command("go", "list", "-deps", "./...")
	dependencies.Dir = root
	dependencyOutput, err := dependencies.CombinedOutput()
	if err != nil {
		t.Fatalf("go list default dependencies: %v\n%s", err, dependencyOutput)
	}
	for _, GPLModule := range []string{"go.mau.fi/whatsmeow", "go.mau.fi/libsignal"} {
		if strings.Contains(string(dependencyOutput), GPLModule) {
			t.Errorf("core default build must not contain WhatsApp GPL dependency %s", GPLModule)
		}
	}

	for _, name := range []string{"whatsapp.go", "init.go", "link.go", "voice.go", "chats.go"} {
		source, err := os.ReadFile(filepath.Join(root, "pkg", "channels", "whatsapp", name))
		if err != nil {
			t.Errorf("read WhatsApp source %s: %v", name, err)
			continue
		}
		if !strings.Contains(string(source), "//go:build whatsapp") {
			t.Errorf("pkg/channels/whatsapp/%s must be excluded from core builds", name)
		}
	}
}
