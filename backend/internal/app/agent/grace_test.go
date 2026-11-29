package agent

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/livekit/protocol/livekit"
)

// lost is the reason for a participant that vanished without a leave (killed
// app, closed tab, dead network).
const lost = livekit.DisconnectReason_CONNECTION_TIMEOUT

func TestParticipantGrace_ReconnectCancelsTimer(t *testing.T) {
	var cancelled atomic.Bool
	g := newParticipantGrace(func() { cancelled.Store(true) }, 40*time.Millisecond)
	g.onDisconnected(lost)
	g.onConnected()
	time.Sleep(80 * time.Millisecond)
	if cancelled.Load() {
		t.Fatal("reconnect should abort the pending cancel")
	}
}

func TestParticipantGrace_DisconnectCancelsAfterDelay(t *testing.T) {
	var cancelled atomic.Bool
	g := newParticipantGrace(func() { cancelled.Store(true) }, 30*time.Millisecond)
	g.onDisconnected(lost)
	if cancelled.Load() {
		t.Fatal("must not cancel before the grace period")
	}
	time.Sleep(80 * time.Millisecond)
	if !cancelled.Load() {
		t.Fatal("expected cancel after the grace period")
	}
}

func TestParticipantGrace_StopPreventsCancel(t *testing.T) {
	var cancelled atomic.Bool
	g := newParticipantGrace(func() { cancelled.Store(true) }, 30*time.Millisecond)
	g.onDisconnected(lost)
	g.stop()
	time.Sleep(80 * time.Millisecond)
	if cancelled.Load() {
		t.Fatal("stop should abort the pending cancel")
	}
}

func TestParticipantGrace_ByDisconnectReason(t *testing.T) {
	for value, name := range livekit.DisconnectReason_name {
		reason := livekit.DisconnectReason(value)
		endsNow := reason == livekit.DisconnectReason_CLIENT_INITIATED
		t.Run(name, func(t *testing.T) {
			var cancelled atomic.Bool
			// A grace far longer than the test: only an immediate end cancels.
			g := newParticipantGrace(func() { cancelled.Store(true) }, time.Hour)
			defer g.stop()
			g.onDisconnected(reason)
			if got := cancelled.Load(); got != endsNow {
				t.Fatalf("ended at once = %v, want %v", got, endsNow)
			}
		})
	}
}

func TestParticipantGrace_EveryOtherReasonStillEndsAfterDelay(t *testing.T) {
	for value, name := range livekit.DisconnectReason_name {
		reason := livekit.DisconnectReason(value)
		if reason == livekit.DisconnectReason_CLIENT_INITIATED {
			continue
		}
		t.Run(name, func(t *testing.T) {
			done := make(chan struct{})
			g := newParticipantGrace(func() { close(done) }, 10*time.Millisecond)
			defer g.stop()
			g.onDisconnected(reason)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("expected cancel after the grace period")
			}
		})
	}
}

func TestParticipantGrace_LeaveAfterALossEndsAtOnce(t *testing.T) {
	var cancels atomic.Int32
	g := newParticipantGrace(func() { cancels.Add(1) }, 30*time.Millisecond)
	g.onDisconnected(lost)
	g.onConnected()
	g.onDisconnected(livekit.DisconnectReason_CLIENT_INITIATED)
	if got := cancels.Load(); got != 1 {
		t.Fatalf("cancels = %d, want 1 at once", got)
	}
	time.Sleep(80 * time.Millisecond)
	if got := cancels.Load(); got != 1 {
		t.Fatalf("cancels = %d, want the earlier grace timer gone", got)
	}
}
