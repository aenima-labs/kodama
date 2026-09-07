package harness

import (
	"sync"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

func TestTurnAndStopSubjects(t *testing.T) {
	t.Parallel()
	if got := TurnSubject("sess-1"); got != "sessions.sess-1.turn" {
		t.Fatalf("TurnSubject = %q", got)
	}
	if got := StopSubject("sess-1"); got != "sessions.sess-1.stop" {
		t.Fatalf("StopSubject = %q", got)
	}
}

func TestWatchStop_CancelsOnPublish(t *testing.T) {
	t.Parallel()
	opts := &natsserver.Options{Port: -1, NoLog: true, NoSigs: true}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5e9) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(func() { nc.Close() })

	canceled := make(chan struct{})
	var once sync.Once
	unsub := WatchStop(nc, "sess-stop", func() { once.Do(func() { close(canceled) }) })
	t.Cleanup(unsub)
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if err := nc.Publish(StopSubject("sess-stop"), nil); err != nil {
		t.Fatalf("publish: %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel not called")
	}
}

func TestWatchStop_NilArgsNoop(t *testing.T) {
	t.Parallel()
	unsub := WatchStop(nil, "sess-1", func() { t.Fatal("cancel") })
	unsub()
	unsub = WatchStop(nil, "", nil)
	unsub()
}
