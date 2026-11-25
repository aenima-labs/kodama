//go:build cgo

// cspell:words strerror uchar

package audio

/*
#cgo pkg-config: opus
#include <opus.h>

// opus_encoder_ctl is variadic, which cgo cannot call.
static int kodama_opus_set_bitrate(OpusEncoder *st, opus_int32 bitrate) {
	return opus_encoder_ctl(st, OPUS_SET_BITRATE(bitrate));
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

// OpusEncoder encodes mono 16-bit PCM into Opus packets through libopus.
// Not safe for concurrent use.
type OpusEncoder struct {
	mu  sync.Mutex
	st  *C.OpusEncoder
	out []byte
}

// NewOpusEncoder returns an encoder for mono PCM at rate (8, 12, 16, 24 or
// 48 kHz), tuned for a voice played back to a listener.
func NewOpusEncoder(rate, bitrate int) (*OpusEncoder, error) {
	var code C.int
	st := C.opus_encoder_create(C.opus_int32(rate), 1, C.OPUS_APPLICATION_AUDIO, &code)
	if code != C.OPUS_OK || st == nil {
		return nil, fmt.Errorf("audio: opus encoder at %d Hz: %s", rate, C.GoString(C.opus_strerror(code)))
	}
	if code := C.kodama_opus_set_bitrate(st, C.opus_int32(bitrate)); code != C.OPUS_OK {
		C.opus_encoder_destroy(st)
		return nil, fmt.Errorf("audio: opus bitrate %d: %s", bitrate, C.GoString(C.opus_strerror(code)))
	}
	return &OpusEncoder{st: st, out: make([]byte, 1500)}, nil
}

// Encode returns one Opus packet for pcm, a frame of 2.5, 5, 10, 20, 40 or
// 60 ms at the encoder's rate.
func (e *OpusEncoder) Encode(pcm []int16) ([]byte, error) {
	if len(pcm) == 0 {
		return nil, fmt.Errorf("audio: opus encode: empty frame")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st == nil {
		return nil, fmt.Errorf("audio: opus encode: encoder closed")
	}
	n := C.opus_encode(e.st, (*C.opus_int16)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)),
		(*C.uchar)(unsafe.Pointer(&e.out[0])), C.opus_int32(len(e.out)))
	if n < 0 {
		return nil, fmt.Errorf("audio: opus encode: %s", C.GoString(C.opus_strerror(n)))
	}
	return append([]byte(nil), e.out[:n]...), nil
}

// Close frees the encoder. Encode fails afterwards.
func (e *OpusEncoder) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st != nil {
		C.opus_encoder_destroy(e.st)
		e.st = nil
	}
}

// libopusDecode decodes mono packets with libopus at rate. The tests check
// the encoder with it: pion/opus decodes SILK only, up to 16 kHz.
func libopusDecode(rate int, packets [][]byte) ([][]int16, error) {
	var code C.int
	st := C.opus_decoder_create(C.opus_int32(rate), 1, &code)
	if code != C.OPUS_OK || st == nil {
		return nil, fmt.Errorf("audio: opus decoder at %d Hz: %s", rate, C.GoString(C.opus_strerror(code)))
	}
	defer C.opus_decoder_destroy(st)
	pcm := make([]int16, rate*120/1000)
	var out [][]int16
	for _, pkt := range packets {
		n := C.opus_decode(st, (*C.uchar)(unsafe.Pointer(&pkt[0])), C.opus_int32(len(pkt)),
			(*C.opus_int16)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)), 0)
		if n < 0 {
			return nil, fmt.Errorf("audio: opus decode: %s", C.GoString(C.opus_strerror(n)))
		}
		out = append(out, append([]int16(nil), pcm[:n]...))
	}
	return out, nil
}
