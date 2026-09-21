// Package audio provides Opus decode, PCM resampling, and WAV wrapping
// for the Kodama real-time voice pipeline.
//
// Decode: github.com/pion/opus (pure Go — no CGo required).
// Encode: build tag "opus_cgo" enables the hraban/opus CGo encoder for Docker builds.
//
// Rate flow:
//
//	LiveKit → 48 kHz Opus RTP → decode → 48 kHz PCM →
//	Resample16k → 16 kHz PCM → WrapWAV → Whisper
//
//	Piper WAV → ParseWAV → PCM (22050 or 16000 Hz) →
//	Resample48k → 48 kHz PCM → (EncodeFrame20ms if CGo) → LiveKit track
package audio

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"

	pionopus "github.com/pion/opus"
)

const (
	// RateRemote is the LiveKit standard Opus sample rate.
	RateRemote = 48000
	// Rate16k is the Whisper expected sample rate.
	Rate16k = 16000
	// FrameSamples48k is 20 ms at 48 kHz.
	FrameSamples48k = 960
	// FrameSamples16k is 20 ms at 16 kHz.
	FrameSamples16k = 320
)

// ---- Decoder (pure Go via pion/opus) ---------------------------------------

// Decoder decodes Opus RTP payloads to int16 PCM at 48 kHz mono.
type Decoder struct {
	dec pionopus.Decoder
	buf []int16 // reusable output buffer
}

// NewDecoder creates a pure-Go Opus decoder for mono 48 kHz audio.
func NewDecoder() (*Decoder, error) {
	dec, err := pionopus.NewDecoderWithOutput(RateRemote, 1)
	if err != nil {
		return nil, fmt.Errorf("pion/opus decoder: %w", err)
	}
	return &Decoder{
		dec: dec,
		buf: make([]int16, FrameSamples48k*2), // generous buffer for variable frame sizes
	}, nil
}

// Decode decodes one Opus packet into int16 PCM at 48 kHz mono.
func (d *Decoder) Decode(payload []byte) ([]int16, error) {
	n, err := d.dec.DecodeToInt16(payload, d.buf)
	if err != nil {
		return nil, fmt.Errorf("opus decode: %w", err)
	}
	out := make([]int16, n)
	copy(out, d.buf[:n])
	return out, nil
}

// ---- Resampling -------------------------------------------------------------

// Resample16k decimates 48 kHz mono int16 PCM to 16 kHz using a simple
// anti-aliasing low-pass filter followed by 3× decimation.
func Resample16k(in []int16) []int16 {
	if len(in) == 0 {
		return nil
	}
	filtered := make([]float64, len(in))
	filtered[0] = float64(in[0])
	for i := 1; i < len(in)-1; i++ {
		filtered[i] = 0.25*float64(in[i-1]) + 0.5*float64(in[i]) + 0.25*float64(in[i+1])
	}
	filtered[len(in)-1] = float64(in[len(in)-1])

	out := make([]int16, len(in)/3)
	for i := range out {
		v := filtered[i*3]
		if v > math.MaxInt16 {
			v = math.MaxInt16
		} else if v < math.MinInt16 {
			v = math.MinInt16
		}
		out[i] = int16(v)
	}
	return out
}

// Resample48k upsamples PCM from srcHz to 48 kHz using linear interpolation.
func Resample48k(in []int16, srcHz int) []int16 {
	if len(in) == 0 || srcHz == 0 || srcHz == RateRemote {
		return in
	}
	outLen := len(in) * RateRemote / srcHz
	out := make([]int16, outLen)
	ratio := float64(len(in)) / float64(outLen)
	for i := range out {
		pos := float64(i) * ratio
		lo := int(pos)
		hi := lo + 1
		frac := pos - float64(lo)
		if hi >= len(in) {
			hi = len(in) - 1
		}
		v := float64(in[lo])*(1-frac) + float64(in[hi])*frac
		if v > math.MaxInt16 {
			v = math.MaxInt16
		} else if v < math.MinInt16 {
			v = math.MinInt16
		}
		out[i] = int16(v)
	}
	return out
}

// ---- WAV helpers -----------------------------------------------------------

// WrapWAV prepends a minimal RIFF WAV header to 16 kHz mono PCM int16 data.
func WrapWAV(pcm []int16) []byte {
	numSamples := len(pcm)
	dataSize := numSamples * 2
	totalSize := 36 + dataSize

	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(totalSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], Rate16k)
	binary.LittleEndian.PutUint32(buf[28:32], Rate16k*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i, s := range pcm {
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(s))
	}
	return buf
}

// ParseWAV extracts int16 samples and the sample rate from a WAV file.
func ParseWAV(wavBytes []byte) ([]int16, int, error) {
	if len(wavBytes) < 44 {
		return nil, 0, fmt.Errorf("wav too short")
	}
	sampleRate := int(binary.LittleEndian.Uint32(wavBytes[24:28]))
	bitsPerSample := int(binary.LittleEndian.Uint16(wavBytes[34:36]))
	if bitsPerSample != 16 {
		return nil, 0, fmt.Errorf("unsupported bits per sample: %d", bitsPerSample)
	}
	raw := wavBytes[44:]
	samples := make([]int16, len(raw)/2)
	for i := range samples {
		samples[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return samples, sampleRate, nil
}

// mp3BitRate is the constant bitrate of ElevenLabs output_format=mp3_44100_128.
const mp3BitRate = 128000

// PlaybackDuration is how long the client will take to play a TTS body.
// WAV (Piper, OpenAI) is read from the RIFF header. MP3 (ElevenLabs
// mp3_44100_128) is estimated from the 128 kbit/s constant bitrate, which
// is what unmuteAfterPlayback needs so the mic stays closed for the reply.
func PlaybackDuration(b []byte) time.Duration {
	if len(b) >= 12 && string(b[0:4]) == "RIFF" {
		return WavDuration(b)
	}
	if isMP3(b) {
		return time.Duration(float64(len(b)*8) / float64(mp3BitRate) * float64(time.Second))
	}
	return 0
}

func isMP3(b []byte) bool {
	if len(b) >= 3 && b[0] == 'I' && b[1] == 'D' && b[2] == '3' {
		return true
	}
	return len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0
}

// WavDuration returns the playback duration of a PCM WAV blob, derived from
// its RIFF header (dataSize / byteRate). Returns 0 for malformed input.
func WavDuration(wav []byte) time.Duration {
	if len(wav) < 44 {
		return 0
	}
	byteRate := binary.LittleEndian.Uint32(wav[28:32])
	dataSize := binary.LittleEndian.Uint32(wav[40:44])
	if byteRate == 0 {
		return 0
	}
	return time.Duration(float64(dataSize) / float64(byteRate) * float64(time.Second))
}

// SplitFrames20ms divides PCM into FrameSamples48k-sized chunks (zero-padded last).
func SplitFrames20ms(pcm []int16) [][]int16 {
	var frames [][]int16
	for len(pcm) > 0 {
		n := FrameSamples48k
		if n > len(pcm) {
			n = len(pcm)
		}
		frame := pcm[:n]
		if len(frame) < FrameSamples48k {
			padded := make([]int16, FrameSamples48k)
			copy(padded, frame)
			frame = padded
		}
		frames = append(frames, frame)
		pcm = pcm[n:]
	}
	return frames
}
