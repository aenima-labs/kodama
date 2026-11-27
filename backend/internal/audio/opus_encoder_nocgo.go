//go:build !cgo

package audio

import "errors"

// ErrNoOpusEncoder is returned by NewOpusEncoder in a build without cgo.
var ErrNoOpusEncoder = errors.New("audio: Opus encoding needs cgo and libopus")

// OpusEncoder is unavailable without cgo.
type OpusEncoder struct{}

// NewOpusEncoder fails without cgo.
func NewOpusEncoder(rate, bitrate int) (*OpusEncoder, error) { return nil, ErrNoOpusEncoder }

// Encode fails without cgo.
func (e *OpusEncoder) Encode(pcm []int16) ([]byte, error) { return nil, ErrNoOpusEncoder }

// Close does nothing without cgo.
func (e *OpusEncoder) Close() {}
