package agent

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionTrackerWaitsThenRefuses(t *testing.T) {
	var tr sessionTracker
	var finished atomic.Bool
	release := make(chan struct{})
	if !tr.start(func() { <-release; finished.Store(true) }) {
		t.Fatal("start refused before close")
	}
	go func() { time.Sleep(20 * time.Millisecond); close(release) }()
	if !tr.closeAndWait(time.Second) {
		t.Fatal("closeAndWait timed out")
	}
	if !finished.Load() {
		t.Fatal("closeAndWait returned before the session finished")
	}
	if tr.start(func() {}) {
		t.Fatal("start accepted after close")
	}
}

func TestSessionTrackerTimesOut(t *testing.T) {
	var tr sessionTracker
	block := make(chan struct{})
	defer close(block)
	tr.start(func() { <-block })
	if tr.closeAndWait(10 * time.Millisecond) {
		t.Fatal("closeAndWait reported done while a session was running")
	}
}
