package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

func TestApplyMemoromePatches_AppendsAndRejectsEscape(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	page := filepath.Join(root, "compiled", "events", "railway-career.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("orig\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patches := []struct {
		Path   string `json:"path"`
		Append string `json:"append"`
	}{
		{Path: "compiled/events/railway-career.md", Append: "CANARY-KDL15\n"},
	}
	if err := applyMemoromePatches(root, patches); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "CANARY-KDL15") {
		t.Fatalf("got %q", got)
	}

	bad := []struct {
		Path   string `json:"path"`
		Append string `json:"append"`
	}{
		{Path: "../outside.md", Append: "nope"},
	}
	if err := applyMemoromePatches(root, bad); err == nil {
		t.Fatal("want escape error")
	}
}

func TestReadConfinedPage_ReadsAndRejectsEscape(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	page := filepath.Join(root, "compiled", "events", "railway-career.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("Elias worked on the railway.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readConfinedPage(root, "compiled/events/railway-career.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(got, "railway") {
		t.Fatalf("got %q", got)
	}
	if _, err := readConfinedPage(root, "../outside.md"); err == nil {
		t.Fatal("want escape error")
	}
}

type listSessionsStub struct {
	list []data.Session
	err  error
}

func (s listSessionsStub) Create(context.Context, data.SessionCreate) error { return nil }
func (s listSessionsStub) Get(context.Context, string) (data.Session, error) {
	return data.Session{}, nil
}
func (s listSessionsStub) AppendTurn(context.Context, string, string, string, string) error {
	return nil
}
func (s listSessionsStub) PutTrace(context.Context, data.SessionTraceRecord) error { return nil }
func (s listSessionsStub) ListTracesBySession(context.Context, string) ([]data.SessionTraceRecord, error) {
	return nil, nil
}
func (s listSessionsStub) SetGuardrails(context.Context, string, string) error { return nil }
func (s listSessionsStub) MarkReady(context.Context, string) error             { return nil }
func (s listSessionsStub) Close(context.Context, string) error                 { return nil }
func (s listSessionsStub) ListByPresence(context.Context, string) ([]data.Session, error) {
	return s.list, s.err
}
func (s listSessionsStub) ListRecent(context.Context, data.ListRecentFilter) ([]data.SessionSummary, error) {
	return nil, nil
}
func (s listSessionsStub) CountRecent(context.Context, data.ListRecentFilter) (int, error) {
	return 0, nil
}

func TestPublishSessionStops_PublishesEachSession(t *testing.T) {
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

	got := make(chan string, 2)
	sub, err := nc.Subscribe("sessions.*.stop", func(msg *nats.Msg) {
		got <- msg.Subject
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	store := listSessionsStub{list: []data.Session{
		{ID: "sess-a"},
		{ID: "sess-b"},
	}}
	publishSessionStops(context.Background(), nc, store, "presence-1")

	want := map[string]bool{harness.StopSubject("sess-a"): true, harness.StopSubject("sess-b"): true}
	for range want {
		select {
		case subj := <-got:
			if !want[subj] {
				t.Fatalf("unexpected subject %q", subj)
			}
			delete(want, subj)
		case <-time.After(2 * time.Second):
			t.Fatalf("missing stops: %v", want)
		}
	}
}

func TestPublishSessionStops_NilNoop(t *testing.T) {
	t.Parallel()
	publishSessionStops(context.Background(), nil, listSessionsStub{list: []data.Session{{ID: "s"}}}, "p")
	publishSessionStops(context.Background(), nil, nil, "")
}
