package agent

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestParticipantGrace_ReconnectCancelsTimer(t *testing.T) {
	var cancelled atomic.Bool
	g := newParticipantGrace(func() { cancelled.Store(true) }, 40*time.Millisecond)
	g.onDisconnected()
	g.onConnected()
	time.Sleep(80 * time.Millisecond)
	if cancelled.Load() {
		t.Fatal("reconnect should abort the pending cancel")
	}
}

func TestParticipantGrace_DisconnectCancelsAfterDelay(t *testing.T) {
	var cancelled atomic.Bool
	g := newParticipantGrace(func() { cancelled.Store(true) }, 30*time.Millisecond)
	g.onDisconnected()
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
	g.onDisconnected()
	g.stop()
	time.Sleep(80 * time.Millisecond)
	if cancelled.Load() {
		t.Fatal("stop should abort the pending cancel")
	}
}
