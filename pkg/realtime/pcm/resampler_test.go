package pcm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"

	"github.com/kayiik/compa/pkg/realtime"
)

func sine(rate realtime.Rate, hz, amplitude float64, seconds int) []byte {
	var pcm []byte
	for i := range int(rate) * seconds {
		value := int16(math.Round(amplitude * 32767 * math.Sin(2*math.Pi*hz*float64(i)/float64(rate))))
		pcm = binary.LittleEndian.AppendUint16(pcm, uint16(value))
	}
	return pcm
}

func convert(t *testing.T, input, output realtime.Rate, data []byte, chunk int) []byte {
	t.Helper()
	r, err := New(input, output)
	if err != nil {
		t.Fatal(err)
	}
	var result []byte
	for len(data) > 0 {
		size := min(chunk, len(data))
		out, err := r.Push(data[:size])
		if err != nil {
			t.Fatal(err)
		}
		result, data = append(result, out...), data[size:]
	}
	tail, err := r.Flush()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.samples) > 2*radius+2 {
		t.Fatal("stream retained unbounded audio history")
	}
	return append(result, tail...)
}

func TestResamplerPreservesFrequencyAmplitudeAndDurationAcrossRates(t *testing.T) {
	for _, pair := range [][2]realtime.Rate{{16000, 24000}, {24000, 16000}} {
		input, output := pair[0], pair[1]
		for _, hz := range []float64{220, 1000, 4000} {
			result := convert(t, input, output, sine(input, hz, 0.5, 1), 957)
			if len(result) != int(output)*2 {
				t.Fatalf("%d -> %d duration: %d bytes", input, output, len(result))
			}
			crossings, sum, samples := 0, 0.0, 0
			previous := int16(0)
			for i := 200; i < len(result)/2-200; i++ {
				value := int16(binary.LittleEndian.Uint16(result[2*i:]))
				if previous < 0 && value >= 0 {
					crossings++
				}
				previous = value
				sum += float64(value) * float64(value)
				samples++
			}
			frequency := float64(crossings) * float64(output) / float64(samples)
			amplitude := math.Sqrt(2*sum/float64(samples)) / 32767
			if math.Abs(frequency/hz-1) > 0.01 || math.Abs(20*math.Log10(amplitude/0.5)) > 1 {
				t.Fatalf("%d -> %d at %.0fHz: got %.2fHz amplitude %.4f", input, output, hz, frequency, amplitude)
			}
		}
	}
}

func TestResamplerChunkBoundariesAndSameRateAreExact(t *testing.T) {
	data := sine(24000, 913, 0.8, 1)
	whole := convert(t, 24000, 16000, data, len(data))
	for _, chunk := range []int{1, 3, 41, 960, 4096} {
		if got := convert(t, 24000, 16000, data, chunk); !bytes.Equal(got, whole) {
			t.Fatalf("chunk size %d changed resampling", chunk)
		}
	}
	if got := convert(t, 24000, 24000, data, 3); !bytes.Equal(data, got) {
		t.Fatal("same-rate conversion changed PCM")
	}
}

func TestResamplerFiltersAliasingAndRejectsTruncatedSamples(t *testing.T) {
	result := convert(t, 24000, 16000, sine(24000, 10000, 0.8, 1), 961)
	sum := 0.0
	for i := 200; i < len(result)/2-200; i++ {
		value := float64(int16(binary.LittleEndian.Uint16(result[2*i:]))) / 32767
		sum += value * value
	}
	if rms := math.Sqrt(sum / float64(len(result)/2-400)); rms > 0.01 {
		t.Fatalf("out-of-band signal aliased into speech: RMS=%f", rms)
	}
	r, err := New(24000, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Push([]byte{1}); err != nil {
		t.Fatal("a chunk boundary was mistaken for a truncated stream")
	}
	if _, err := r.Flush(); !errors.Is(err, realtime.ErrInvalidPCM) {
		t.Fatal("odd trailing byte was silently fabricated/dropped")
	}
	if _, err := r.Push(nil); !errors.Is(err, realtime.ErrClosed) {
		t.Fatal("finished resampler accepted more audio")
	}
	if _, err := New(44100, 24000); err == nil {
		t.Fatal("unsupported provider sample rate accepted")
	}
}
