package harness_test

import (
	"encoding/binary"
	"testing"
)

// TestTTSChunkFormat verifies that the [offset BE][total BE][data] framing
// used by sendTtsAudio (voice_session.go) can be decoded by the Flutter
// client's reassembly algorithm.
//
// The format is:
//
//	bytes 0-3: uint32 big-endian byte offset of this chunk in the full audio
//	bytes 4-7: uint32 big-endian total length of the full audio
//	bytes 8+ : raw audio chunk data
//
// This test acts as a contract test between the Go server and the Dart client.
func TestTTSChunkFormat_Roundtrip(t *testing.T) {
	t.Parallel()

	const chunkSize = 800 - 8 // matches ttsChunkSize: maxDataMessage less the header

	// Simulate encoding the way sendTtsAudio does.
	audio := make([]byte, 40*1024) // 40 KB synthetic WAV
	for i := range audio {
		audio[i] = byte(i % 251)
	}
	total := len(audio)
	var packets [][]byte
	for start := 0; start < total; start += chunkSize {
		end := start + chunkSize
		if end > total {
			end = total
		}
		payload := make([]byte, 8+end-start)
		binary.BigEndian.PutUint32(payload[0:4], uint32(start))
		binary.BigEndian.PutUint32(payload[4:8], uint32(total))
		copy(payload[8:], audio[start:end])
		packets = append(packets, payload)
	}

	// Verify packet count.
	wantPackets := (total + chunkSize - 1) / chunkSize
	if len(packets) != wantPackets {
		t.Errorf("packet count = %d, want %d", len(packets), wantPackets)
	}

	// Simulate the Flutter client reassembly algorithm.
	buf := make([]byte, total)
	received := 0
	for _, p := range packets {
		if len(p) < 8 {
			t.Fatalf("packet too short: %d bytes", len(p))
		}
		offset := binary.BigEndian.Uint32(p[0:4])
		pTotal := binary.BigEndian.Uint32(p[4:8])
		chunk := p[8:]

		if int(pTotal) != total {
			t.Errorf("pTotal = %d, want %d", pTotal, total)
		}
		if int(offset)+len(chunk) > total {
			t.Fatalf("chunk out of range: offset=%d len=%d total=%d", offset, len(chunk), total)
		}
		copy(buf[offset:], chunk)
		received += len(chunk)
	}

	if received != total {
		t.Errorf("reassembled %d bytes, want %d", received, total)
	}
	for i, b := range buf {
		want := byte(i % 251)
		if b != want {
			t.Errorf("byte[%d] = 0x%02x, want 0x%02x", i, b, want)
			break
		}
	}
}

// TestTTSChunkFormat_SingleChunk verifies audio that fits in one chunk.
func TestTTSChunkFormat_SingleChunk(t *testing.T) {
	t.Parallel()
	audio := []byte("RIFF....fake-wav-data")
	total := len(audio)

	payload := make([]byte, 8+total)
	binary.BigEndian.PutUint32(payload[0:4], 0) // offset=0
	binary.BigEndian.PutUint32(payload[4:8], uint32(total))
	copy(payload[8:], audio)

	gotOffset := binary.BigEndian.Uint32(payload[0:4])
	gotTotal := binary.BigEndian.Uint32(payload[4:8])
	gotChunk := payload[8:]

	if gotOffset != 0 {
		t.Errorf("offset = %d, want 0", gotOffset)
	}
	if int(gotTotal) != total {
		t.Errorf("total = %d, want %d", gotTotal, total)
	}
	if string(gotChunk) != string(audio) {
		t.Errorf("chunk data mismatch")
	}
}
