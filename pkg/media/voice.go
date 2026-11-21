package media

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const MaxVoiceBytes = 8 << 20

// VoiceRecording describes a session-owned recording, not temporary turn
// media. The client message ID correlates live transcription and history.
type VoiceRecording struct {
	ID         string    `json:"id"`
	MessageID  string    `json:"message_id"`
	DurationMS int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
	Transcript string    `json:"transcript,omitempty"`
	Error      string    `json:"error,omitempty"`
}

func (r VoiceRecording) URL() string { return "/web/media/" + r.ID }

// VoiceStore keeps recordings below a sessions directory. Its IDs contain a
// hash of the web session, never a caller-chosen path. Ordinary media cleanup
// borrows these files; deleting the session owns their lifetime.
type VoiceStore struct {
	Dir string // <sessions>/voice
}

var voiceIDPattern = regexp.MustCompile(`^voice-([0-9a-f]{64})-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

func voiceSessionDir(sessionID string) string {
	hash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(sessionID))))
	return hex.EncodeToString(hash[:])
}

func voiceFile(id string) (string, error) {
	parts := voiceIDPattern.FindStringSubmatch(id)
	if parts == nil {
		return "", fmt.Errorf("invalid voice recording id")
	}
	return filepath.Join(parts[1], parts[2]), nil
}

func (s VoiceStore) Create(sessionID, messageID string, wav []byte) (VoiceRecording, error) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(messageID) == "" || len(messageID) > 200 {
		return VoiceRecording{}, fmt.Errorf("voice messages require a session and a message id (at most 200 bytes)")
	}
	duration, err := validateVoiceWAV(wav)
	if err != nil {
		return VoiceRecording{}, err
	}
	if s.Dir == "" {
		return VoiceRecording{}, fmt.Errorf("voice storage unavailable")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return VoiceRecording{}, err
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return VoiceRecording{}, err
	}
	defer root.Close()
	dir := voiceSessionDir(sessionID)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return VoiceRecording{}, err
	}
	r := VoiceRecording{ID: "voice-" + dir + "-" + uuid.NewString(), MessageID: strings.TrimSpace(messageID),
		DurationMS: duration, CreatedAt: time.Now().UTC()}
	name, _ := voiceFile(r.ID)
	f, err := root.OpenFile(name+".wav", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return VoiceRecording{}, err
	}
	_, writeErr := f.Write(wav)
	closeErr := f.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr == nil {
		writeErr = writeVoiceMetadata(root, name, r)
	}
	if writeErr != nil {
		_ = root.Remove(name + ".wav")
		return VoiceRecording{}, writeErr
	}
	return r, nil
}

func (s VoiceStore) Load(id string) (VoiceRecording, error) {
	name, err := voiceFile(id)
	if err != nil {
		return VoiceRecording{}, err
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return VoiceRecording{}, err
	}
	defer root.Close()
	data, err := root.ReadFile(name + ".json")
	if err != nil {
		return VoiceRecording{}, err
	}
	var r VoiceRecording
	if err := json.Unmarshal(data, &r); err != nil {
		return VoiceRecording{}, err
	}
	if r.ID != id {
		return VoiceRecording{}, fmt.Errorf("voice recording id mismatch")
	}
	return r, nil
}

// Resolve also works in a new process, without the general store's ref map.
func (s VoiceStore) Resolve(id string) (string, MediaMeta, error) {
	if _, err := s.Load(id); err != nil {
		return "", MediaMeta{}, err
	}
	name, _ := voiceFile(id)
	return filepath.Join(s.Dir, name+".wav"), MediaMeta{
		Filename: "voice.wav", ContentType: "audio/wav", Source: "web", CleanupPolicy: CleanupPolicyForgetOnly,
	}, nil
}

func (s VoiceStore) SetTranscript(id, text, failure string) error {
	r, err := s.Load(id)
	if err != nil {
		return err
	}
	if failure != "" && failure != "failed" && failure != "no_speech" {
		return fmt.Errorf("unknown voice transcription error")
	}
	r.Transcript, r.Error = text, failure
	name, _ := voiceFile(id)
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return writeVoiceMetadata(root, name, r)
}

func writeVoiceMetadata(root *os.Root, name string, r VoiceRecording) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	// Replace atomically: a crash cannot turn a completed transcript into a
	// partly written JSON file. Never recreate a deleted session's directory.
	tmp := name + "." + uuid.NewString() + ".tmp"
	defer func() { _ = root.Remove(tmp) }()
	if err := root.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return root.Rename(tmp, name+".json")
}

func (s VoiceStore) DeleteSession(sessionID string) error {
	root, err := os.OpenRoot(s.Dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(voiceSessionDir(sessionID))
}

// Delete removes an upload that could not be handed to the gateway.
func (s VoiceStore) Delete(id string) error {
	name, err := voiceFile(id)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, ext := range []string{".wav", ".json"} {
		if err := root.Remove(name + ext); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// validateVoiceWAV checks the actual PCM format and data duration, not a
// duration claimed in JSON. The web recorder produces 16-bit PCM WAV.
func validateVoiceWAV(data []byte) (int64, error) {
	if len(data) > MaxVoiceBytes {
		return 0, fmt.Errorf("voice recording exceeds the 8 MiB limit")
	}
	if len(data) < 44 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" ||
		uint64(binary.LittleEndian.Uint32(data[4:8]))+8 != uint64(len(data)) {
		return 0, fmt.Errorf("voice recording must be a valid PCM WAV file")
	}
	var byteRate, blockAlign, audioBytes uint64
	var seenFormat, seenData bool
	for pos := 12; pos < len(data); {
		if pos+8 > len(data) {
			return 0, fmt.Errorf("incomplete WAV chunk")
		}
		size := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		end := uint64(pos) + 8 + size
		if end > uint64(len(data)) {
			return 0, fmt.Errorf("incomplete WAV chunk")
		}
		chunk := data[pos+8 : int(end)]
		switch string(data[pos : pos+4]) {
		case "fmt ":
			if seenFormat || len(chunk) < 16 || binary.LittleEndian.Uint16(chunk[:2]) != 1 {
				return 0, fmt.Errorf("voice recording must use PCM WAV")
			}
			seenFormat = true
			channels := binary.LittleEndian.Uint16(chunk[2:4])
			sampleRate := uint64(binary.LittleEndian.Uint32(chunk[4:8]))
			byteRate = uint64(binary.LittleEndian.Uint32(chunk[8:12]))
			blockAlign = uint64(binary.LittleEndian.Uint16(chunk[12:14]))
			bits := binary.LittleEndian.Uint16(chunk[14:16])
			if channels < 1 || channels > 2 || bits != 16 || sampleRate == 0 ||
				blockAlign != uint64(channels)*2 || byteRate != sampleRate*blockAlign {
				return 0, fmt.Errorf("voice recording must use mono or stereo 16-bit PCM WAV")
			}
		case "data":
			if seenData {
				return 0, fmt.Errorf("voice recording has multiple data chunks")
			}
			seenData, audioBytes = true, size
		}
		pos = int(end + size%2)
		if pos > len(data) {
			return 0, fmt.Errorf("incomplete WAV padding")
		}
	}
	if !seenFormat || !seenData || audioBytes == 0 || audioBytes%blockAlign != 0 {
		return 0, fmt.Errorf("voice recording contains no valid PCM samples")
	}
	duration := (audioBytes*1000 + byteRate - 1) / byteRate
	if duration > 5*60*1000 {
		return 0, fmt.Errorf("voice recording exceeds the 5 minute limit")
	}
	return int64(duration), nil
}
