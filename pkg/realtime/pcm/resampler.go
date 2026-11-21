// Package pcm provides streaming, cgo-free mono PCM16 little-endian conversion.
package pcm

import (
	"encoding/binary"
	"errors"
	"math"

	"github.com/kayiik/compa/pkg/realtime"
)

const radius = 32

// Resampler uses a normalized Hann-windowed sinc low-pass filter. The supported
// ratios have at most three phases; coefficients are precomputed, not evaluated
// per audio sample. A small lookahead (<3ms) preserves chunk-boundary continuity.
// One stream owns an instance; Push and Flush must not be called concurrently.
type Resampler struct {
	input, output realtime.Rate
	step, phases  int64
	coefficients  [][]float64
	samples       []float64
	base, total   int64
	position      int64
	carry         byte
	hasCarry      bool
	closed        bool
}

func New(input, output realtime.Rate) (*Resampler, error) {
	valid := func(rate realtime.Rate) bool { return rate == realtime.Rate16k || rate == realtime.Rate24k }
	if !valid(input) || !valid(output) {
		return nil, errors.New("pcm: sample rates must be 16000 or 24000 Hz")
	}
	r := &Resampler{input: input, output: output}
	divisor := int64(8000)
	if input == output {
		divisor = int64(input)
	}
	r.step, r.phases = int64(input)/divisor, int64(output)/divisor
	cutoff := 0.45 * math.Min(1, float64(output)/float64(input))
	for phase := range r.phases {
		weights := make([]float64, 2*radius+1)
		sum := 0.0
		for offset := -radius; offset <= radius; offset++ {
			distance := float64(offset) - float64(phase)/float64(r.phases)
			if math.Abs(distance) >= radius {
				continue
			}
			x := 2 * cutoff * distance
			sinc := 1.0
			if x != 0 {
				sinc = math.Sin(math.Pi*x) / (math.Pi * x)
			}
			weight := 2 * cutoff * sinc * (0.5 + 0.5*math.Cos(math.Pi*distance/radius))
			weights[offset+radius], sum = weight, sum+weight
		}
		for i := range weights {
			weights[i] /= sum
		}
		r.coefficients = append(r.coefficients, weights)
	}
	return r, nil
}

// Push accepts arbitrary byte chunks, retaining an odd byte until the next
// chunk. No sample, phase or filter state is lost at a transport boundary.
func (r *Resampler) Push(pcm []byte) ([]byte, error) {
	if r.closed {
		return nil, realtime.ErrClosed
	}
	if r.hasCarry && len(pcm) > 0 {
		r.samples = append(r.samples, float64(int16(uint16(r.carry)|uint16(pcm[0])<<8)))
		r.total++
		pcm, r.hasCarry = pcm[1:], false
	}
	for len(pcm) >= 2 {
		r.samples = append(r.samples, float64(int16(binary.LittleEndian.Uint16(pcm))))
		r.total++
		pcm = pcm[2:]
	}
	if len(pcm) == 1 {
		r.carry, r.hasCarry = pcm[0], true
	}
	return r.render(false), nil
}

// Flush zero-pads the filter tail and returns exactly the remaining duration's
// samples. An unmatched trailing byte is an error rather than fabricated audio.
func (r *Resampler) Flush() ([]byte, error) {
	if r.closed {
		return nil, realtime.ErrClosed
	}
	r.closed = true
	if r.hasCarry {
		return nil, realtime.ErrInvalidPCM
	}
	return r.render(true), nil
}

func (r *Resampler) render(flush bool) []byte {
	var output []byte
	for center := r.position / r.phases; center < r.total; center = r.position / r.phases {
		if !flush && r.input != r.output && center+radius >= r.total {
			break
		}
		value := 0.0
		if r.input == r.output {
			value = r.samples[center-r.base]
		} else {
			for index, weight := range r.coefficients[r.position%r.phases] {
				sample := center + int64(index-radius)
				if sample >= r.base && sample < r.total {
					value += r.samples[sample-r.base] * weight
				}
			}
		}
		value = math.Max(-32768, math.Min(32767, math.Round(value)))
		output = binary.LittleEndian.AppendUint16(output, uint16(int16(value)))
		r.position += r.step
	}
	keep := min(r.total, max(r.base, r.position/r.phases-radius))
	if dropped := keep - r.base; dropped > 0 {
		copy(r.samples, r.samples[dropped:])
		r.samples = r.samples[:int64(len(r.samples))-dropped]
		r.base = keep
	}
	return output
}
