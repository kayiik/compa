package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/compute"
	"github.com/kayiik/compa/pkg/config"
)

type battleMarker struct {
	Compita string `json:"compita"`
	Message string `json:"message"`
	Event   string `json:"event"`
	At      int64  `json:"at"`
}

func appendBattleMarker(markerPath string, marker battleMarker) {
	if markerPath == "" {
		return
	}
	blob, err := json.Marshal(marker)
	if err != nil {
		return
	}
	file, err := os.OpenFile(markerPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(blob, '\n'))
}

func TestMain(m *testing.M) {
	if os.Getenv("COMPA_BATTLE_HELPER") == "1" {
		home := os.Getenv("COMPA_HOME")
		compitaID := filepath.Base(filepath.Clean(home))
		message := ""
		for i := 0; i+1 < len(os.Args); i++ {
			if os.Args[i] == "-m" {
				message = os.Args[i+1]
				break
			}
		}
		markerPath := os.Getenv("COMPA_BATTLE_MARKER")
		appendBattleMarker(markerPath, battleMarker{
			Compita: compitaID, Message: message, Event: "start", At: time.Now().UnixNano(),
		})
		time.Sleep(300 * time.Millisecond)
		appendBattleMarker(markerPath, battleMarker{
			Compita: compitaID, Message: message, Event: "end", At: time.Now().UnixNano(),
		})
		fmt.Printf("battle compita %s: %s\n", compitaID, message)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type battleInterval struct {
	compita string
	message string
	start   int64
	end     int64
}

func readBattleIntervals(t *testing.T, markerPath string) []battleInterval {
	t.Helper()
	blob, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	started := map[string]battleMarker{}
	var intervals []battleInterval
	for _, line := range bytes.Split(blob, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var marker battleMarker
		if err := json.Unmarshal(line, &marker); err != nil {
			t.Fatalf("marker line %q: %v", line, err)
		}
		key := marker.Compita + "\x00" + marker.Message
		if marker.Event == "start" {
			started[key] = marker
			continue
		}
		if marker.Event == "end" {
			begin := started[key]
			intervals = append(intervals, battleInterval{
				compita: marker.Compita,
				message: marker.Message,
				start:   begin.At,
				end:     marker.At,
			})
		}
	}
	return intervals
}

func overlaps(a, b battleInterval) bool {
	return a.start < b.end && b.start < a.end
}

func TestHeadlessCompitaBattleParallelAndSerial(t *testing.T) {
	computeBroker = compute.NewBroker()
	compitaLocks = sync.Map{}
	turnBases = sync.Map{}
	objectiveRuns.mu.Lock()
	objectiveRuns.ctx, objectiveRuns.stop = context.WithCancel(context.Background())
	objectiveRuns.runs = map[string]*objectiveRun{}
	objectiveRuns.mu.Unlock()

	mux := computeMux(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvBinary, exe)
	t.Setenv("COMPA_BATTLE_HELPER", "1")
	markerPath := filepath.Join(t.TempDir(), "battle-markers.jsonl")
	t.Setenv("COMPA_BATTLE_MARKER", markerPath)

	if rec := computeCall(mux, "PUT", "/api/compute/enabled", `{"enabled":true}`); rec.Code != 200 {
		t.Fatalf("enable compute = %d: %s", rec.Code, rec.Body)
	}
	for _, name := range []string{"Ana", "Bo"} {
		body := `{"name":"` + name + `","compute_id":"this-computer","isolation":"shared","approvals":"open","model_route":"ollama/qwen3:8b"}`
		if rec := computeCall(mux, "POST", "/api/compitas", body); rec.Code != 201 {
			t.Fatalf("create %s = %d: %s", name, rec.Code, rec.Body)
		}
	}

	jobs := []struct {
		compita string
		message string
	}{
		{"ana", "alpha-one"},
		{"ana", "alpha-two"},
		{"bo", "bravo-one"},
	}
	type result struct {
		compita string
		message string
		code    int
		body    string
	}
	results := make(chan result, len(jobs))
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Add(1)
		go func(job struct {
			compita string
			message string
		}) {
			defer wg.Done()
			rec := computeCall(mux, "POST", "/api/compitas/"+job.compita+"/chat", `{"message":"`+job.message+`"}`)
			results <- result{
				compita: job.compita,
				message: job.message,
				code:    rec.Code,
				body:    rec.Body.String(),
			}
		}(job)
	}
	wg.Wait()
	close(results)

	for got := range results {
		if got.code != 200 {
			t.Fatalf("chat %s/%s = %d: %s", got.compita, got.message, got.code, got.body)
		}
		want := "battle compita " + got.compita + ": " + got.message
		if !strings.Contains(got.body, want) {
			t.Fatalf("chat %s/%s missing %q: %s", got.compita, got.message, want, got.body)
		}
	}

	intervals := readBattleIntervals(t, markerPath)
	sort.Slice(intervals, func(i, j int) bool {
		if intervals[i].compita != intervals[j].compita {
			return intervals[i].compita < intervals[j].compita
		}
		return intervals[i].start < intervals[j].start
	})
	var ana, bo []battleInterval
	for _, interval := range intervals {
		if interval.compita == "ana" {
			ana = append(ana, interval)
		}
		if interval.compita == "bo" {
			bo = append(bo, interval)
		}
	}
	if len(ana) != 2 || len(bo) != 1 {
		t.Fatalf("battle markers = %+v", intervals)
	}
	if overlaps(ana[0], ana[1]) {
		t.Fatalf("Ana turns overlapped: %+v", ana)
	}
	crossCompitaOverlap := false
	for _, a := range ana {
		for _, b := range bo {
			if overlaps(a, b) {
				crossCompitaOverlap = true
			}
		}
	}
	if !crossCompitaOverlap {
		t.Fatalf("different Compitas did not overlap: ana=%+v bo=%+v", ana, bo)
	}

	anaHistory := computeCall(mux, "GET", "/api/compitas/ana/chat", "").Body.String()
	if !strings.Contains(anaHistory, "alpha-one") || !strings.Contains(anaHistory, "alpha-two") ||
		strings.Contains(anaHistory, "bravo-one") {
		t.Fatalf("Ana history cross-talk: %s", anaHistory)
	}
	boHistory := computeCall(mux, "GET", "/api/compitas/bo/chat", "").Body.String()
	if !strings.Contains(boHistory, "bravo-one") || strings.Contains(boHistory, "alpha-one") ||
		strings.Contains(boHistory, "alpha-two") {
		t.Fatalf("Bo history cross-talk: %s", boHistory)
	}
	state := computeCall(mux, "GET", "/api/compute", "").Body.String()
	if strings.Count(state, `"name":"Ana"`) != 1 || strings.Count(state, `"name":"Bo"`) != 1 {
		t.Fatalf("multiple Compitas missing from state: %s", state)
	}
	if strings.Count(state, `"model_route":"ollama/qwen3:8b"`) != 2 {
		t.Fatalf("multiple Compitas missing Ollama model route: %s", state)
	}
}
