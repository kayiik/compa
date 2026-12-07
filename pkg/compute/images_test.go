package compute

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/kayiik/compa/pkg/config"
)

// AC2: use exactly the release's image, retaining local development and both
// independent overrides. These tests also exercise the actual docker run args.
func TestCompitaImagesMatchTheBuildAndRespectOverrides(t *testing.T) {
	old := config.Version
	t.Cleanup(func() { config.Version = old })
	for _, tc := range []struct{ version, tag string }{
		{"1.2.3", "1.2.3"}, {"v0.0.4", "0.0.4"}, {"0.0.0", "0.0.0"},
		{"dev", ""}, {"", ""}, {"01.2.3", ""}, {"1.2", ""},
		{"1.2.3-4-gabcdef", ""}, {"../other", ""},
	} {
		t.Run(tc.version, func(t *testing.T) {
			config.Version = tc.version
			for _, browser := range []bool{false, true} {
				name := "compa-compita"
				if browser {
					name += "-browser"
				}
				want := name + ":local"
				if tc.tag != "" {
					want = "ghcr.io/kayiik/" + name + ":" + tc.tag
				}
				r := Runner{Home: t.TempDir()}
				turn := Turn{CompitaID: "ana", Isolation: IsolationContainer, Session: "s", Browser: browser}
				cmd, err := r.command(context.Background(), turn)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(strings.Join(cmd.Args, " "), " "+want+" agent ") {
					t.Fatalf("docker args = %v, want image %s", cmd.Args, want)
				}
				r.Image, r.BrowserImage = "custom/kernel:test", "custom/browser:test"
				want = r.Image
				if browser {
					want = r.BrowserImage
				}
				if got := r.image(browser); got != want {
					t.Fatalf("override = %s, want %s", got, want)
				}
			}
		})
	}
}

// Re-execute the test binary as Docker, including on Windows. This tests real
// exec.Cmd exit codes/streams without Docker, a shell, or a provider account.
func fakeImageDocker(t *testing.T, mode string, calls *[][]string) func(context.Context, ...string) *exec.Cmd {
	t.Helper()
	return func(ctx context.Context, args ...string) *exec.Cmd {
		*calls = append(*calls, append([]string(nil), args...))
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestImageDockerProcess$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "COMPA_TEST_DOCKER_PROCESS="+mode)
		return cmd
	}
}

func TestImageDockerProcess(t *testing.T) {
	mode := os.Getenv("COMPA_TEST_DOCKER_PROCESS")
	if mode == "" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if len(args) == 0 {
		os.Exit(2)
	}
	switch args[0] {
	case "image":
		if mode == "present" {
			os.Exit(0)
		}
		if mode == "unavailable" {
			fmt.Fprintln(os.Stderr, "permission denied while connecting to the Docker daemon")
		} else {
			fmt.Fprintln(os.Stderr, "Error response from daemon: No such image: test/image:1")
		}
		os.Exit(1)
	case "pull":
		fmt.Println("layer: Downloading 50%")
		if mode == "denied" {
			fmt.Fprintln(os.Stderr, "pull access denied: registry authorization failed")
			os.Exit(1)
		}
		fmt.Fprint(os.Stderr, "layer: Pull complete") // no final newline
	case "run":
		fmt.Println(`{"type":"final","text":"ready"}`)
	case "ps", "rm":
	default:
		os.Exit(2)
	}
	os.Exit(0)
}

// AC3: a cached image avoids the network; a cold image is pulled all the way
// before docker run; a pull error or inaccessible daemon never starts a turn.
func TestCompitaPullsOnlyMissingImagesBeforeStarting(t *testing.T) {
	for _, mode := range []string{"present", "missing", "denied", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			var calls [][]string
			r := Runner{Home: t.TempDir(), Image: "test/image:1", dockerCommand: fakeImageDocker(t, mode, &calls)}
			var events []StreamEvent
			reply, err := r.RunStream(context.Background(), Turn{
				CompitaID: "ana", Isolation: IsolationContainer, Session: "s", Message: "hi",
			}, func(e StreamEvent) { events = append(events, e) })
			var commands []string
			for _, call := range calls {
				commands = append(commands, call[0])
			}
			got := strings.Join(commands, ",")
			switch mode {
			case "present":
				if err != nil || reply != "ready" || got != "ps,image,run" || len(events) != 0 {
					t.Fatalf("cached image: reply=%q err=%v commands=%s events=%+v", reply, err, got, events)
				}
			case "missing":
				if err != nil || reply != "ready" || got != "ps,image,pull,run" {
					t.Fatalf("cold image: reply=%q err=%v commands=%s", reply, err, got)
				}
				if len(events) < 3 || events[0].State != "start" || events[1].State != "progress" || events[len(events)-1].State != "done" {
					t.Fatalf("pull progress = %+v", events)
				}
				if !strings.Contains(events[1].Detail, "Downloading 50%") {
					t.Fatalf("download detail missing: %+v", events)
				}
			case "denied":
				if err == nil || !strings.Contains(err.Error(), "registry authorization failed") || got != "ps,image,pull" {
					t.Fatalf("failed pull: err=%v commands=%s", err, got)
				}
				if events[len(events)-1].State != "error" {
					t.Fatalf("failure not reported: %+v", events)
				}
			case "unavailable":
				if err == nil || !strings.Contains(err.Error(), "permission denied") || got != "ps,image" {
					t.Fatalf("unavailable daemon: err=%v commands=%s", err, got)
				}
			}
		})
	}
}

func TestCompitaPullRespectsTurnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls [][]string
	fake := fakeImageDocker(t, "missing", &calls)
	r := Runner{Home: t.TempDir(), Image: "test/image:1", dockerCommand: func(ctx context.Context, args ...string) *exec.Cmd {
		if args[0] == "pull" {
			cancel()
		}
		return fake(ctx, args...)
	}}
	_, err := r.RunStream(ctx, Turn{CompitaID: "ana", Isolation: IsolationContainer}, func(StreamEvent) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pull = %v", err)
	}
	for _, call := range calls {
		if call[0] == "run" {
			t.Fatal("a canceled pull must not start the turn")
		}
	}
}

func TestCompitaPullOutputIsBounded(t *testing.T) {
	var lines []string
	w := &pullProgress{onLine: func(s string) { lines = append(lines, s) }}
	_, _ = w.Write([]byte(strings.Repeat("x", 100_000)))
	if len(w.pending) > 4096 {
		t.Fatalf("partial line grew to %d bytes", len(w.pending))
	}
	_, _ = w.Write([]byte("\nlast error"))
	w.flush()
	if w.last != "last error" || len(lines) != 1 || len(lines[0]) > 4096 {
		t.Fatalf("bounded progress: last=%q, lines=%v", w.last, lines)
	}
}
