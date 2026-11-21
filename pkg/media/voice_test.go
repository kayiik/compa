package media

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func voiceWAV(sampleRate, samples int) []byte {
	wav := make([]byte, 44+samples*2)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], uint32(sampleRate))
	binary.LittleEndian.PutUint32(wav[28:], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(samples*2))
	return wav
}

func TestVoiceRecordingSurvivesRestartAndTurnCleanupButNotSessionDeletion(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "voice")
	s := VoiceStore{Dir: dir}
	wav := voiceWAV(16_000, 160)
	one, err := s.Create("Session-A", "client-1", wav)
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.Create("session-b", "client-2", wav)
	if err != nil {
		t.Fatal(err)
	}
	if one.DurationMS != 10 || one.MessageID != "client-1" {
		t.Fatalf("recording metadata = %+v", one)
	}
	if err := s.SetTranscript(one.ID, "hello", ""); err != nil {
		t.Fatal(err)
	}
	// No in-memory index is carried into the new store.
	s = VoiceStore{Dir: dir}
	recording, err := s.Load(one.ID)
	if err != nil || recording.Transcript != "hello" {
		t.Fatalf("after restart: %+v, %v", recording, err)
	}
	path, meta, err := s.Resolve(one.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, wav) {
		t.Fatalf("saved audio changed: %v", err)
	}
	if runtime.GOOS != "windows" {
		for _, ext := range []string{".wav", ".json"} {
			info, err := os.Stat(strings.TrimSuffix(path, ".wav") + ext)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("private file %s: %v, %v", ext, info, err)
			}
		}
	}
	temporary := NewFileMediaStore()
	if _, err := temporary.Store(path, meta, "turn-1"); err != nil {
		t.Fatal(err)
	}
	if err := temporary.ReleaseAll("turn-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("turn cleanup removed session audio: %v", err)
	}
	if err := s.DeleteSession("SESSION-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("session deletion kept the audio: %v", err)
	}
	if _, err := s.Load(one.ID); !os.IsNotExist(err) {
		t.Fatalf("session deletion kept the metadata: %v", err)
	}
	if _, err := s.Load(two.ID); err != nil {
		t.Fatalf("deleting a session touched another's audio: %v", err)
	}
	if err := s.SetTranscript(one.ID, "late result", ""); err == nil {
		t.Fatal("a late transcript must not recreate a deleted session")
	}
}

func TestVoiceWAVLimitsAndValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		wav  []byte
	}{
		{"empty", nil},
		{"not-wav", bytes.Repeat([]byte("x"), 100)},
		{"truncated", voiceWAV(16_000, 160)[:50]},
		{"empty-audio", voiceWAV(16_000, 0)},
		{"size", make([]byte, MaxVoiceBytes+1)},
		{"duration", voiceWAV(8_000, 8_000*301)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateVoiceWAV(tc.wav); err == nil {
				t.Fatal("invalid recording accepted")
			}
		})
	}
	if duration, err := validateVoiceWAV(voiceWAV(8_000, 8_000*300)); err != nil || duration != 300_000 {
		t.Fatalf("five-minute boundary: %d, %v", duration, err)
	}
	badRate := voiceWAV(16_000, 160)
	binary.LittleEndian.PutUint32(badRate[28:], 1)
	if _, err := validateVoiceWAV(badRate); err == nil {
		t.Fatal("inconsistent WAV rate accepted")
	}
	compressed := voiceWAV(16_000, 160)
	binary.LittleEndian.PutUint16(compressed[20:], 3)
	if _, err := validateVoiceWAV(compressed); err == nil {
		t.Fatal("non-PCM WAV accepted")
	}
}

func TestVoiceRecordingRejectsPathsAndKeepsTranscriptionErrors(t *testing.T) {
	s := VoiceStore{Dir: t.TempDir()}
	for _, id := range []string{"", "../secret", "voice-../../secret", "voice-" + strings.Repeat("a", 64) + "-../../secret"} {
		if _, err := s.Load(id); err == nil {
			t.Fatalf("accepted path %q", id)
		}
	}
	recording, err := s.Create("../session", "client-1", voiceWAV(16_000, 160))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetTranscript(recording.ID, "", "no_speech"); err != nil {
		t.Fatal(err)
	}
	reloaded, err := s.Load(recording.ID)
	if err != nil || reloaded.Error != "no_speech" || reloaded.Transcript != "" {
		t.Fatalf("saved error: %+v, %v", reloaded, err)
	}
	if err := s.SetTranscript(recording.ID, "", "provider secret details"); err == nil {
		t.Fatal("raw provider error must not be persisted as a protocol error")
	}
	if err := s.Delete(recording.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(recording.ID); !os.IsNotExist(err) {
		t.Fatalf("failed-upload cleanup left metadata: %v", err)
	}
}
