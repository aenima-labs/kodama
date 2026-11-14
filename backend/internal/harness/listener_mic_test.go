package harness

import (
	"context"
	"testing"
	"time"
)

func TestAwaitListenerMic(t *testing.T) {
	saved := listenerMicWait
	listenerMicWait = 150 * time.Millisecond
	defer func() { listenerMicWait = saved }()

	took := func(ch <-chan struct{}) time.Duration {
		vs := &VoiceSession{sessionID: "s", deps: VoiceSessionDeps{ListenerMic: ch}}
		start := time.Now()
		vs.awaitListenerMic(context.Background())
		return time.Since(start)
	}
	if d := took(nil); d > 20*time.Millisecond {
		t.Fatalf("no signal to wait for, but waited %s", d)
	}
	live := make(chan struct{})
	close(live)
	if d := took(live); d > 20*time.Millisecond {
		t.Fatalf("microphone already live, but waited %s", d)
	}
	late := make(chan struct{})
	go func() { time.Sleep(40 * time.Millisecond); close(late) }()
	if d := took(late); d < 30*time.Millisecond || d > 120*time.Millisecond {
		t.Fatalf("microphone live after 40ms, waited %s", d)
	}
	if d := took(make(chan struct{})); d < 140*time.Millisecond {
		t.Fatalf("no microphone: greeted after %s, before the %s limit", d, listenerMicWait)
	}
}
