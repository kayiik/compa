package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/health"
	"github.com/kayiik/compa/pkg/pid"
)

func TestGatewayPortZeroPublishesBoundPortAndPreservesConfig(t *testing.T) {
	t.Setenv("COMPA_GATEWAY_PORT", "")
	t.Setenv("COMPA_GATEWAY_HOST", "")
	home := t.TempDir()
	configPath := filepath.Join(home, "config.json")
	cfg := config.DefaultConfig()
	cfg.Gateway.Host, cfg.Gateway.Port, cfg.Gateway.HotReload = "127.0.0.1", 0, false
	cfg.Gateway.LogLevel = "error"
	cfg.Agents.Defaults.Workspace = filepath.Join(home, "workspace")
	cfg.Agents.Defaults.ModelName = ""
	cfg.Heartbeat.Enabled = false
	cfg.Devices.Enabled = false
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	wantDigest := config.NewRestartSignature(loaded).Digest()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGatewayPortZeroHelper$")
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if !strings.HasPrefix(name, "COMPA_") && !strings.HasSuffix(name, "_API_KEY") && !strings.HasSuffix(name, "_TOKEN") {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	cmd.Env = append(cmd.Env, "GO_WANT_GATEWAY_PORT_ZERO_HELPER=1", "COMPA_HOME="+home, "COMPA_CONFIG="+configPath)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- cmd.Wait() }()
	waited := false
	defer func() {
		if waited {
			return
		}
		cancel()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("gateway helper cleanup deadline exceeded")
		}
	}()
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	var data *pid.PidFileData
	var ready health.StatusResponse
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-finished:
			waited = true
			t.Fatalf("gateway helper exited before ready: %v\n%s", err, output.String())
		default:
		}
		data = pid.ReadPidFileWithCheck(home)
		if data != nil && data.PID == cmd.Process.Pid && data.Port > 0 {
			response, err := client.Get("http://" + net.JoinHostPort(data.Host, strconv.Itoa(data.Port)) + "/ready")
			if err == nil {
				decodeErr := json.NewDecoder(response.Body).Decode(&ready)
				_ = response.Body.Close()
				if response.StatusCode == http.StatusOK && decodeErr == nil {
					break
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if data == nil || data.Port <= 0 || ready.Status != "ready" {
		t.Fatal("port-0 gateway did not publish a reachable ready address")
	}
	if ready.ConfigDigest != wantDigest {
		t.Fatal("binding port 0 changed the applied restart signature")
	}
	after, err := config.LoadConfig(configPath)
	if err != nil || after.Gateway.Port != 0 {
		t.Fatalf("saved port changed after binding: %v", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+net.JoinHostPort(data.Host, strconv.Itoa(data.Port))+"/shutdown", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+data.Token)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("shutdown status = %d", response.StatusCode)
	}
	select {
	case err := <-finished:
		waited = true
		if err != nil {
			t.Fatalf("gateway helper exit: %v\n%s", err, output.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gateway helper did not stop after its authenticated shutdown")
	}
}

func TestGatewayPortZeroHelper(t *testing.T) {
	if os.Getenv("GO_WANT_GATEWAY_PORT_ZERO_HELPER") != "1" {
		return
	}
	if err := Run(false, os.Getenv("COMPA_HOME"), os.Getenv("COMPA_CONFIG"), true); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
