package compute

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/kayiik/compa/pkg/config"
)

// Releases currently accept only vMAJOR.MINOR.PATCH. Match that contract,
// rather than treating a git-describe development build as a published tag.
var imageVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// DefaultImage matches this kernel's release, or the source-built local image
// for a development build. Runner.Image overrides it.
func DefaultImage() string { return defaultImage("compa-compita") }

// DefaultBrowserImage is the corresponding image with Chromium and its live
// view. Runner.BrowserImage overrides it.
func DefaultBrowserImage() string { return defaultImage("compa-compita-browser") }

func defaultImage(name string) string {
	version := strings.TrimPrefix(config.Version, "v")
	if imageVersion.MatchString(version) {
		return "ghcr.io/kayiik/" + name + ":" + version
	}
	return name + ":local"
}

func (r Runner) image(browser bool) string {
	if browser {
		if r.BrowserImage != "" {
			return r.BrowserImage
		}
		return DefaultBrowserImage()
	}
	if r.Image != "" {
		return r.Image
	}
	return DefaultImage()
}

func (r Runner) docker(ctx context.Context, args ...string) *exec.Cmd {
	var cmd *exec.Cmd
	if r.dockerCommand != nil {
		cmd = r.dockerCommand(ctx, args...)
	} else {
		cmd = exec.CommandContext(ctx, "docker", args...)
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// ensureImage finishes pulling before a turn starts. Docker run uses
// --pull=never so it cannot silently do a second, unreported pull.
func (r Runner) ensureImage(ctx context.Context, image string, onEvent func(StreamEvent)) error {
	inspectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	out, err := r.docker(inspectCtx, "image", "inspect", "--", image).CombinedOutput()
	inspectErr := inspectCtx.Err()
	cancel()
	if err == nil {
		return nil
	}
	if inspectErr != nil {
		return fmt.Errorf("compute: checking image %s: %w", image, inspectErr)
	}
	// Do not confuse an unavailable daemon or a permission error with a
	// missing image. Pulling cannot repair either of those.
	detail := strings.TrimSpace(string(out))
	lower := strings.ToLower(detail)
	if !strings.Contains(lower, "no such image") && !strings.Contains(lower, "no such object") {
		return fmt.Errorf("compute: checking image %s: %w: %s", image, err, detail)
	}
	emit := func(state, detail string) {
		if onEvent != nil {
			onEvent(StreamEvent{Type: "tool", Tool: "docker pull", State: state, Detail: detail})
		}
	}
	emit("start", image)
	pullCtx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop()
	progress := &pullProgress{onLine: func(line string) { emit("progress", image+": "+line) }}
	cmd := r.docker(pullCtx, "pull", "--", image)
	// The same writer for both streams makes os/exec serialize writes.
	cmd.Stdout, cmd.Stderr = progress, progress
	err = cmd.Run()
	progress.flush()
	if err != nil {
		if pullCtx.Err() != nil {
			err = pullCtx.Err()
		}
		if progress.last != "" {
			err = fmt.Errorf("%w: %s", err, progress.last)
		}
		err = fmt.Errorf("compute: pulling image %s: %w", image, err)
		emit("error", err.Error())
		return err
	}
	emit("done", image)
	return nil
}

// pullProgress keeps only a bounded partial line and the last error/progress
// line. Docker can produce a great deal of output; neither memory nor the
// live-event transport should grow with the size of the download.
type pullProgress struct {
	pending  []byte
	last     string
	lastSent time.Time
	onLine   func(string)
}

func (w *pullProgress) Write(p []byte) (int, error) {
	w.pending = append(w.pending, p...)
	for {
		i := bytes.IndexAny(w.pending, "\r\n")
		if i < 0 {
			break
		}
		w.line(w.pending[:i])
		w.pending = w.pending[i+1:]
	}
	if len(w.pending) > 4096 {
		w.pending = w.pending[len(w.pending)-4096:]
	}
	return len(p), nil
}

func (w *pullProgress) flush() {
	if len(w.pending) != 0 {
		w.line(w.pending)
		w.pending = nil
	}
}

func (w *pullProgress) line(raw []byte) {
	if len(raw) > 4096 {
		raw = raw[len(raw)-4096:]
	}
	line := strings.TrimSpace(string(raw))
	if line == "" {
		return
	}
	w.last = line
	if time.Since(w.lastSent) >= 200*time.Millisecond {
		w.lastSent = time.Now()
		w.onLine(line)
	}
}
