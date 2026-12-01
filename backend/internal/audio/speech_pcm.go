// cspell:words hajimehoshi sinc

package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/hajimehoshi/go-mp3"
)

// SpeechPCM decodes a synthesised clip to mono 16-bit PCM at rate, for the
// agent's voice track. It takes what the TTS providers return: WAV (Piper,
// fillers made from it) and MP3 (ElevenLabs at 44.1 kHz, OpenAI at 24 kHz).
func SpeechPCM(clip []byte, rate int) ([]int16, error) {
	var (
		pcm []int16
		src int
		err error
	)
	switch {
	case len(clip) >= 12 && string(clip[0:4]) == "RIFF" && string(clip[8:12]) == "WAVE":
		pcm, src, err = wavPCM(clip)
	case isMP3(clip):
		pcm, src, err = mp3PCM(clip)
	default:
		return nil, errors.New("audio: speech clip is neither WAV nor MP3")
	}
	if err != nil {
		return nil, err
	}
	return Resample(pcm, src, rate), nil
}

// wavPCM reads a 16-bit PCM WAV, walking its chunks rather than assuming
// a 44-byte header, and mixes it down to mono.
func wavPCM(b []byte) ([]int16, int, error) {
	var rate, channels int
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		body := b[off+8:]
		if size < len(body) {
			body = body[:size]
		}
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, 0, errors.New("audio: wav fmt chunk too short")
			}
			format := binary.LittleEndian.Uint16(body[0:2])
			channels = int(binary.LittleEndian.Uint16(body[2:4]))
			rate = int(binary.LittleEndian.Uint32(body[4:8]))
			bits := binary.LittleEndian.Uint16(body[14:16])
			if (format != 1 && format != 0xFFFE) || bits != 16 || channels < 1 || rate <= 0 {
				return nil, 0, fmt.Errorf("audio: wav is not 16-bit PCM (format %d, %d bits, %d channels, %d Hz)", format, bits, channels, rate)
			}
		case "data":
			if rate == 0 {
				return nil, 0, errors.New("audio: wav data before fmt")
			}
			return mixDown(body, channels), rate, nil
		}
		off += 8 + size + size&1
	}
	return nil, 0, errors.New("audio: wav has no data chunk")
}

func mp3PCM(b []byte) ([]int16, int, error) {
	d, err := mp3.NewDecoder(bytes.NewReader(b))
	if err != nil {
		return nil, 0, fmt.Errorf("audio: mp3: %w", err)
	}
	raw, err := io.ReadAll(d)
	if err != nil && len(raw) == 0 {
		return nil, 0, fmt.Errorf("audio: mp3 decode: %w", err)
	}
	// go-mp3 always gives 16-bit stereo.
	return mixDown(raw, 2), d.SampleRate(), nil
}

// mixDown averages interleaved 16-bit little-endian channels into mono.
func mixDown(b []byte, channels int) []int16 {
	n := len(b) / (2 * channels)
	out := make([]int16, n)
	for i := range out {
		var sum int
		for c := range channels {
			sum += int(int16(binary.LittleEndian.Uint16(b[2*(i*channels+c):])))
		}
		out[i] = int16(sum / channels)
	}
	return out
}

// resampleZeros is how many zero crossings of the low-pass kernel each
// side of an output sample takes in: 16 keeps the passband flat to within
// a few percent of the cut-off and aliasing below -70 dB with the Blackman
// window.
const resampleZeros = 16

// resampleMaxPhases bounds the precomputed kernel for rate pairs whose
// ratio does not reduce to a small fraction; positions are then rounded to
// the nearest of this many phases.
const resampleMaxPhases = 1024

// Resample converts mono PCM from rate from to rate to with a windowed-sinc
// low-pass that cuts off just below the lower of the two Nyquist rates, so
// 44.1 kHz speech brought down to 24 kHz does not fold its top octave back
// into the voice.
func Resample(in []int16, from, to int) []int16 {
	if from == to || len(in) == 0 || from <= 0 || to <= 0 {
		return in
	}
	g := gcd(from, to)
	up, down := to/g, from/g // output i sits at input position i*down/up
	phases := up
	if phases > resampleMaxPhases {
		phases = resampleMaxPhases
	}
	// Cut-off in cycles per input sample, a little under the Nyquist rate
	// of the slower side.
	cutoff := 0.5 * 0.95 * math.Min(1, float64(to)/float64(from))
	half := float64(resampleZeros) / (2 * cutoff)
	reach := int(math.Ceil(half))
	taps := 2 * reach
	kernel := make([]float64, phases*taps)
	for p := range phases {
		frac := float64(p) / float64(phases)
		row := kernel[p*taps : (p+1)*taps]
		var sum float64
		for j := range taps {
			x := frac - float64(j-reach+1) // distance from input sample k0+j-reach+1
			row[j] = lowPass(x, cutoff, half)
			sum += row[j]
		}
		for j := range row {
			row[j] /= sum
		}
	}
	n := int(int64(len(in)) * int64(to) / int64(from))
	out := make([]int16, n)
	for i := range out {
		pos := int64(i) * int64(down)
		k0 := int(pos / int64(up))
		p := int(pos % int64(up))
		if phases != up {
			p = int(int64(p) * int64(phases) / int64(up))
		}
		row := kernel[p*taps : (p+1)*taps]
		var acc float64
		first := k0 - reach + 1
		for j, c := range row {
			if k := first + j; k >= 0 && k < len(in) {
				acc += float64(in[k]) * c
			}
		}
		out[i] = int16(math.Max(math.MinInt16, math.Min(math.MaxInt16, math.Round(acc))))
	}
	return out
}

// lowPass is the Blackman-windowed ideal low-pass at cutoff (cycles per
// sample) x samples from its centre, zero beyond half.
func lowPass(x, cutoff, half float64) float64 {
	if math.Abs(x) >= half {
		return 0
	}
	u := x / half
	w := 0.42 + 0.5*math.Cos(math.Pi*u) + 0.08*math.Cos(2*math.Pi*u)
	arg := 2 * cutoff * x
	sinc := 1.0
	if arg != 0 {
		sinc = math.Sin(math.Pi*arg) / (math.Pi * arg)
	}
	return 2 * cutoff * sinc * w
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
