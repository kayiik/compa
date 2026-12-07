package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kayiik/compa/internal/module"
	"github.com/kayiik/compa/pkg/modproto"
)

func TestDisabledModuleAPICannotInvokeAndReenableRestoresInvocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMPA_HOME", home)
	installAPIFakeModule(t, home)

	configPath := filepath.Join(home, "config.json")
	handler := NewHandler(configPath)
	moduleRestarts := 0
	restart := func() (int, error) {
		moduleRestarts++
		return 123, nil
	}
	handler.SetGatewayRestartAfterModuleChange(restart)
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	originalInvoke := moduleInvokeRunner
	invocations := 0
	moduleInvokeRunner = func(ctx context.Context, runner *module.Runner, descriptor *modproto.Descriptor, request *modproto.Request) (*module.Result, error) {
		invocations++
		return originalInvoke(ctx, runner, descriptor, request)
	}
	t.Cleanup(func() { moduleInvokeRunner = originalInvoke })

	setEnabled := func(mux *http.ServeMux, enabled bool) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]bool{"enabled": enabled})
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(
			http.MethodPost, "/api/modules/fake/enabled", bytes.NewReader(body),
		))
		return recorder
	}
	invoke := func(mux *http.ServeMux) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(
			http.MethodPost,
			"/api/modules/fake/invoke",
			strings.NewReader(`{"capability":"fake.echo","input":{"name":"hello"},"approved":true}`),
		))
		return recorder
	}

	if recorder := setEnabled(mux, false); recorder.Code != http.StatusOK {
		t.Fatalf("disable status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if moduleRestarts != 1 {
		t.Fatalf("disable gateway restarts=%d, want 1", moduleRestarts)
	}

	// New handler/mux models a backend restart reading the persisted marker.
	restarted := NewHandler(configPath)
	restarted.SetGatewayRestartAfterModuleChange(restart)
	restartedMux := http.NewServeMux()
	restarted.RegisterRoutes(restartedMux)
	workspace := filepath.Join(home, "workspace")
	recorder := invoke(restartedMux)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("disabled invoke status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var refusal map[string]string
	if err := json.Unmarshal(recorder.Body.Bytes(), &refusal); err != nil {
		t.Fatalf("decode disabled refusal: %v: %s", err, recorder.Body.String())
	}
	if !strings.Contains(refusal["error"], `module "fake" is disabled`) || !strings.Contains(refusal["error"], "re-enable") {
		t.Fatalf("disabled refusal is not actionable: %q", refusal["error"])
	}
	if _, err := os.Stat(workspace); !os.IsNotExist(err) {
		t.Fatalf("disabled invoke reached workspace/root preparation: stat error=%v", err)
	}
	if invocations != 0 {
		t.Fatalf("disabled invoke reached subprocess runner %d time(s)", invocations)
	}

	if recorder = setEnabled(restartedMux, true); recorder.Code != http.StatusOK {
		t.Fatalf("re-enable status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if moduleRestarts != 2 {
		t.Fatalf("re-enable gateway restarts=%d, want 2", moduleRestarts)
	}
	recorder = invoke(restartedMux)
	if recorder.Code != http.StatusOK {
		t.Fatalf("enabled invoke status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var result InvokeResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode invoke result: %v: %s", err, recorder.Body.String())
	}
	if !result.OK || result.Module != "fake" || result.Capability != "fake.echo" {
		t.Fatalf("enabled invocation not restored: %#v", result)
	}
	if invocations != 1 {
		t.Fatalf("re-enabled invocation count=%d, want 1", invocations)
	}
}

func TestModuleInstallAndRemoveRefreshGateway(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMPA_HOME", home)

	name := "fake"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	source := filepath.Join(t.TempDir(), name)
	command := exec.Command("go", "build", "-o", source, "../../../cmd/fakemodule")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build fake module: %v: %s", err, output)
	}

	handler := NewHandler(filepath.Join(home, "config.json"))
	moduleRestarts := 0
	handler.SetGatewayRestartAfterModuleChange(func() (int, error) {
		moduleRestarts++
		return 123, nil
	})
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	body, _ := json.Marshal(map[string]string{"path": source})
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(
		http.MethodPost, "/api/modules/install", bytes.NewReader(body),
	))
	if recorder.Code != http.StatusOK {
		t.Fatalf("install status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if moduleRestarts != 1 {
		t.Fatalf("install gateway restarts=%d, want 1", moduleRestarts)
	}

	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(
		http.MethodDelete, "/api/modules/fake", nil,
	))
	if recorder.Code != http.StatusOK {
		t.Fatalf("remove status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if moduleRestarts != 2 {
		t.Fatalf("remove gateway restarts=%d, want 2", moduleRestarts)
	}
}

func TestModuleMutationsSucceedWhenGatewayRefreshFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMPA_HOME", home)

	name := "fake"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	source := filepath.Join(t.TempDir(), name)
	command := exec.Command("go", "build", "-o", source, "../../../cmd/fakemodule")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build fake module: %v: %s", err, output)
	}

	handler := NewHandler(filepath.Join(home, "config.json"))
	handler.SetGatewayRestartAfterModuleChange(func() (int, error) {
		return 0, errors.New("refresh failed")
	})
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	body, _ := json.Marshal(map[string]string{"path": source})
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(
		http.MethodPost, "/api/modules/install", bytes.NewReader(body),
	))
	if recorder.Code != http.StatusOK {
		t.Fatalf("install status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "gateway_refresh_error") {
		t.Fatalf("install did not report gateway refresh failure: %s", recorder.Body.String())
	}

	body, _ = json.Marshal(map[string]bool{"enabled": false})
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(
		http.MethodPost, "/api/modules/fake/enabled", bytes.NewReader(body),
	))
	if recorder.Code != http.StatusOK {
		t.Fatalf("disable status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "gateway_refresh_error") {
		t.Fatalf("disable did not report gateway refresh failure: %s", recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(
		http.MethodDelete, "/api/modules/fake", nil,
	))
	if recorder.Code != http.StatusOK {
		t.Fatalf("remove status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "gateway_refresh_error") {
		t.Fatalf("remove did not report gateway refresh failure: %s", recorder.Body.String())
	}
}
