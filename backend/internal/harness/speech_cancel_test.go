package harness

import (
	"context"
	"testing"
	"time"
)

// TestWithSpeechCancel_NilChannel verifies the no-op passthrough when VAD
// speech-start signalling isn't wired up (deps.SpeechStartCh == nil): the
// returned context must be the same context, and check() must always report
// "not superseded".
func TestWithSpeechCancel_NilChannel(t *testing.T) {
	vs := &VoiceSession{}
	ctx := context.Background()

	child, check := vs.withSpeechCancel(ctx)
	if child != ctx {
		t.Fatal("expected passthrough context when SpeechStartCh is nil")
	}
	if check() {
		t.Fatal("expected check() to report false when SpeechStartCh is nil")
	}
}

// TestWithSpeechCancel_SupersededBySpeech verifies that a signal on
// SpeechStartCh cancels the returned child context and check() reports true.
func TestWithSpeechCancel_SupersededBySpeech(t *testing.T) {
	ch := make(chan struct{}, 1)
	vs := &VoiceSession{deps: VoiceSessionDeps{SpeechStartCh: ch}}
	ctx := context.Background()

	child, check := vs.withSpeechCancel(ctx)

	ch <- struct{}{}

	select {
	case <-child.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("expected child context to be cancelled after speech-start signal")
	}

	if !check() {
		t.Fatal("expected check() to report superseded after speech-start signal")
	}
}

// TestWithSpeechCancel_NoSignalMeansNotSuperseded verifies that a normal
// (non-cancelled) call is correctly reported as not superseded, and that
// check() cleans up without hanging or panicking.
func TestWithSpeechCancel_NoSignalMeansNotSuperseded(t *testing.T) {
	ch := make(chan struct{}, 1)
	vs := &VoiceSession{deps: VoiceSessionDeps{SpeechStartCh: ch}}
	ctx := context.Background()

	child, check := vs.withSpeechCancel(ctx)
	if child.Err() != nil {
		t.Fatal("expected child context to be live before any signal")
	}
	if check() {
		t.Fatal("expected check() to report false when no signal was ever sent")
	}

	// Idempotency/safety: a lingering signal sent after check() has already
	// stopped the watcher must not retroactively flip anything or panic.
	select {
	case ch <- struct{}{}:
	default:
	}
}

// TestDrainSpeechStart verifies that a buffered signal is discarded, and
// that a subsequent withSpeechCancel watcher does NOT see it as new — this
// is exactly the "don't misattribute this chunk's own speech-start signal to
// the next classifier call" guarantee processTurn relies on.
func TestDrainSpeechStart(t *testing.T) {
	ch := make(chan struct{}, 1)
	vs := &VoiceSession{deps: VoiceSessionDeps{SpeechStartCh: ch}}

	// Simulate a stale signal already buffered (e.g. this chunk's own
	// idle→speaking transition, fired before it paused and flushed).
	ch <- struct{}{}

	vs.drainSpeechStart()

	_, check := vs.withSpeechCancel(context.Background())
	// Give the watcher goroutine a moment to have observed the (now-empty)
	// channel if it were going to fire spuriously.
	time.Sleep(20 * time.Millisecond)
	if check() {
		t.Fatal("expected drained stale signal not to supersede a fresh watcher")
	}
}

// TestDrainSpeechStart_NilChannel verifies drainSpeechStart is a safe no-op
// when SpeechStartCh isn't wired up.
func TestDrainSpeechStart_NilChannel(t *testing.T) {
	vs := &VoiceSession{}
	vs.drainSpeechStart() // must not panic
}
