// cspell:words libmp

package audio

import (
	"bytes"
	"encoding/binary"
	"math"
	"os/exec"
	"testing"
)

func sine(rate int, hz, seconds, amp float64) []int16 {
	out := make([]int16, int(float64(rate)*seconds))
	for i := range out {
		out[i] = int16(amp * math.Sin(2*math.Pi*hz*float64(i)/float64(rate)))
	}
	return out
}

func rms(pcm []int16) float64 {
	var sum float64
	for _, v := range pcm {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(pcm)))
}

// crossings counts sign changes, about twice the frequency per second.
func crossings(pcm []int16) int {
	n := 0
	for i := 1; i < len(pcm); i++ {
		if (pcm[i-1] < 0) != (pcm[i] < 0) {
			n++
		}
	}
	return n
}

// wavBytes builds a 16-bit PCM WAV with a LIST chunk ahead of the data, as
// some encoders write.
func wavBytes(rate, channels int, interleaved []int16) []byte {
	var b bytes.Buffer
	data := make([]byte, 2*len(interleaved))
	for i, v := range interleaved {
		binary.LittleEndian.PutUint16(data[2*i:], uint16(v))
	}
	list := []byte("INFOISFT\x05\x00\x00\x00test\x00\x00") // odd-sized payload, padded
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(4+8+16+8+len(list)+8+len(data)))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(channels), uint32(rate), uint32(rate * 2 * channels), uint16(2 * channels), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("LIST")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(list)-1))
	b.Write(list)
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

func TestResample_KeepsAToneAndItsLevel(t *testing.T) {
	for _, tc := range []struct{ from, to int }{{44100, 24000}, {22050, 24000}, {16000, 24000}, {48000, 24000}} {
		in := sine(tc.from, 1000, 1, 10000)
		out := Resample(in, tc.from, tc.to)
		if want := tc.to; len(out) != want {
			t.Fatalf("%d→%d: %d samples, want %d", tc.from, tc.to, len(out), want)
		}
		// Ignore the edges, where the kernel runs off the input.
		mid := out[200 : len(out)-200]
		if got := crossings(mid) * tc.to / len(mid) / 2; got < 990 || got > 1010 {
			t.Fatalf("%d→%d: tone at %d Hz, want 1000", tc.from, tc.to, got)
		}
		if r := rms(mid) / rms(in); r < 0.97 || r > 1.03 {
			t.Fatalf("%d→%d: level ×%.3f", tc.from, tc.to, r)
		}
	}
}

// A tone above the new Nyquist rate is filtered out, not folded back into
// the voice band.
func TestResample_DoesNotAlias(t *testing.T) {
	in := sine(44100, 15000, 1, 10000)
	out := Resample(in, 44100, 24000)
	if r := rms(out[200:len(out)-200]) / rms(in); r > 0.01 {
		t.Fatalf("15 kHz tone came through at ×%.4f (want < 0.01, -40 dB)", r)
	}
}

func TestSpeechPCM_WAVStereoWithExtraChunk(t *testing.T) {
	mono := sine(22050, 440, 0.5, 8000)
	stereo := make([]int16, 2*len(mono))
	for i, v := range mono {
		stereo[2*i], stereo[2*i+1] = v, v
	}
	pcm, err := SpeechPCM(wavBytes(22050, 2, stereo), 24000)
	if err != nil {
		t.Fatal(err)
	}
	if len(pcm) != 12000 {
		t.Fatalf("%d samples, want 12000", len(pcm))
	}
	if r := rms(pcm[200:len(pcm)-200]) / rms(mono); r < 0.97 || r > 1.03 {
		t.Fatalf("level ×%.3f", r)
	}
}

func TestSpeechPCM_MP3(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	// What ElevenLabs sends: 44.1 kHz mono MP3 at 128 kbit/s.
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=1",
		"-ac", "1", "-c:a", "libmp3lame", "-b:a", "128k", "-f", "mp3", "pipe:1")
	mp3, err := cmd.Output()
	if err != nil {
		t.Skipf("ffmpeg mp3 encode unavailable: %v", err)
	}
	pcm, err := SpeechPCM(mp3, 24000)
	if err != nil {
		t.Fatal(err)
	}
	// The decoder keeps the encoder's delay and padding: a few frames.
	if len(pcm) < 24000 || len(pcm) > 24000+3*1152*24000/44100 {
		t.Fatalf("%d samples for 1 s", len(pcm))
	}
	if got := crossings(pcm[2400:21600]) * 24000 / 19200 / 2; got < 430 || got > 450 {
		t.Fatalf("tone at %d Hz, want 440", got)
	}
}

func TestSpeechPCM_RefusesOtherFormats(t *testing.T) {
	if _, err := SpeechPCM([]byte("OggS\x00\x02"), 24000); err == nil {
		t.Fatal("an Ogg stream decoded")
	}
}

func BenchmarkResample44kTo24k(b *testing.B) {
	in := sine(44100, 300, 10, 10000)
	b.ResetTimer()
	for range b.N {
		Resample(in, 44100, 24000)
	}
}
