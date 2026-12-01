package handoff

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func opts(instance string, revision int) Options {
	return Options{
		Instance:  instance,
		Revision:  revision,
		Stale:     200 * time.Millisecond,
		WaitMax:   300 * time.Millisecond,
		Poll:      5 * time.Millisecond,
		Heartbeat: 20 * time.Millisecond,
	}
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestClaimWithNoRecordIsImmediate(t *testing.T) {
	s := &MemStore{}
	if err := Claim(ctxT(t), s, opts("a", 1)); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot(); got.Instance != "a" || got.State != StateActive {
		t.Fatalf("record = %+v", got)
	}
}

// The deploy case: a live owner is fenced, releases, and only then does the
// new instance become active.
func TestClaimWaitsForLiveOwnerToRelease(t *testing.T) {
	ctx := ctxT(t)
	s := &MemStore{}
	old := opts("old", 1)
	old.WaitMax = 5 * time.Second // the claimer must not proceed on timeout here
	if err := Claim(ctx, s, old); err != nil {
		t.Fatal(err)
	}

	w := NewWatcher(s, old)
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go func() { _ = w.Run(watchCtx) }()

	var released atomic.Bool
	go func() {
		<-w.Fenced()
		time.Sleep(30 * time.Millisecond) // drain + Litestream sync
		released.Store(true)
		if err := Release(ctx, s, old); err != nil {
			t.Error(err)
		}
	}()

	newer := opts("new", 2)
	newer.WaitMax = 5 * time.Second
	if err := Claim(ctx, s, newer); err != nil {
		t.Fatal(err)
	}
	if !released.Load() {
		t.Fatal("new instance became active before the old one released")
	}
	if got := s.Snapshot(); got.Instance != "new" || got.State != StateActive || got.Previous != "old" || !got.PreviousReleased {
		t.Fatalf("record = %+v", got)
	}
}

func TestClaimTakesOverStaleOrReleasedOwner(t *testing.T) {
	for _, state := range []string{StateActive, StateReleased} {
		s := &MemStore{}
		hb := time.Now()
		if state == StateActive {
			hb = hb.Add(-time.Second) // older than Stale
		}
		_ = s.Put(context.Background(), Record{Instance: "old", Revision: 1, State: state, Heartbeat: hb}, 0)
		start := time.Now()
		if err := Claim(ctxT(t), s, opts("new", 2)); err != nil {
			t.Fatal(err)
		}
		if time.Since(start) > 100*time.Millisecond {
			t.Fatalf("%s owner: claim waited %v", state, time.Since(start))
		}
	}
}

func TestClaimProceedsAfterWaitMaxWhenOwnerIsSilent(t *testing.T) {
	ctx := ctxT(t)
	s := &MemStore{}
	_ = s.Put(ctx, Record{Instance: "old", Revision: 1, State: StateActive, Heartbeat: time.Now()}, 0)
	// Keep the old owner's heartbeat fresh without ever releasing, as an
	// instance running code from before the handoff would not.
	o := opts("new", 2)
	o.Stale = time.Hour
	start := time.Now()
	if err := Claim(ctx, s, o); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < o.WaitMax {
		t.Fatalf("claim returned after %v, before WaitMax %v", d, o.WaitMax)
	}
	if got := s.Snapshot(); got.State != StateActive || got.Instance != "new" {
		t.Fatalf("record = %+v", got)
	}
}

func TestOlderRevisionNeverClaimsFromNewer(t *testing.T) {
	ctx := ctxT(t)
	s := &MemStore{}
	_ = s.Put(ctx, Record{Instance: "new", Revision: 5, State: StateActive, Heartbeat: time.Now()}, 0)
	holdCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = Hold(holdCtx, s, opts("new", 5)) }()

	err := Claim(ctx, s, opts("restarted-old", 4))
	if !errors.Is(err, ErrSuperseded) {
		t.Fatalf("err = %v, want ErrSuperseded", err)
	}
	if got := s.Snapshot(); got.Instance != "new" || got.State != StateActive {
		t.Fatalf("record changed: %+v", got)
	}
}

func TestSecondClaimerWinsAndFirstLoses(t *testing.T) {
	ctx := ctxT(t)
	s := &MemStore{}
	_ = s.Put(ctx, Record{Instance: "old", Revision: 1, State: StateActive, Heartbeat: time.Now()}, 0)
	holdCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = Hold(holdCtx, s, opts("old", 1)) }() // alive, never releases

	first := opts("b", 2)
	first.WaitMax = 5 * time.Second
	errB := make(chan error, 1)
	go func() { errB <- Claim(ctx, s, first) }()
	for s.Snapshot().Instance != "b" {
		time.Sleep(time.Millisecond)
	}

	second := opts("c", 3)
	second.WaitMax = 5 * time.Second
	errC := make(chan error, 1)
	go func() { errC <- Claim(ctx, s, second) }()

	if err := <-errB; !errors.Is(err, ErrLost) {
		t.Fatalf("first claimer: %v, want ErrLost", err)
	}
	if got := s.Snapshot(); got.Instance != "c" || got.Previous != "old" {
		t.Fatalf("record = %+v", got)
	}
	stop()
	if err := Release(ctx, s, opts("old", 1)); err != nil {
		t.Fatal(err)
	}
	if err := <-errC; err != nil {
		t.Fatalf("second claimer: %v", err)
	}
}

func TestWatcherHeartbeatsThenExitsWhenNewOwnerDies(t *testing.T) {
	ctx := ctxT(t)
	s := &MemStore{}
	o := opts("old", 1)
	if err := Claim(ctx, s, o); err != nil {
		t.Fatal(err)
	}
	first := s.Snapshot().Heartbeat
	w := NewWatcher(s, o)
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	time.Sleep(60 * time.Millisecond)
	if !s.Snapshot().Heartbeat.After(first) {
		t.Fatal("watcher did not refresh the heartbeat")
	}

	// A claimer appears, then dies without ever heartbeating again.
	rec, gen, _ := s.Get(ctx)
	_ = s.Put(ctx, Record{Instance: "new", Revision: 2, State: StateWaiting, Heartbeat: time.Now(), Previous: rec.Instance}, gen)
	select {
	case <-w.Fenced():
	case <-time.After(time.Second):
		t.Fatal("watcher did not fence")
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrOwnerGone) {
			t.Fatalf("Run = %v, want ErrOwnerGone", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not notice the dead claimer")
	}
}

func TestReleaseOnExitMarksReleased(t *testing.T) {
	ctx := ctxT(t)
	s := &MemStore{}
	if err := Claim(ctx, s, opts("a", 1)); err != nil {
		t.Fatal(err)
	}
	if err := Release(ctx, s, opts("a", 1)); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot(); got.State != StateReleased {
		t.Fatalf("record = %+v", got)
	}
	// Someone else's record is left alone.
	if err := Release(ctx, s, opts("stranger", 1)); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot(); got.Instance != "a" {
		t.Fatalf("record = %+v", got)
	}
}

func TestRevisionNumber(t *testing.T) {
	for name, want := range map[string]int{
		"kodama-dev-00042-xyz": 42,
		"kodama-dev-00042-123": 42,
		"kodama-00007-abc":     7,
		"":                     0,
		"local":                0,
	} {
		if got := RevisionNumber(name); got != want {
			t.Errorf("RevisionNumber(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestGCSStoreMapsStatuses(t *testing.T) {
	var stored []byte
	var gen int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/storage/v1/b/bkt/o/"+url.PathEscape(Object):
			if gen == 0 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("X-Goog-Generation", "1"+strings.Repeat("0", int(gen)))
			_, _ = w.Write(stored)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/storage/v1/b/bkt/o":
			if r.URL.Query().Get("name") != Object {
				http.Error(w, "bad name", http.StatusBadRequest)
				return
			}
			want := "0"
			if gen > 0 {
				want = "1" + strings.Repeat("0", int(gen))
			}
			if r.URL.Query().Get("ifGenerationMatch") != want {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			stored, gen = buf, gen+1
		default:
			http.Error(w, r.Method+" "+r.URL.String(), http.StatusTeapot)
		}
	}))
	defer srv.Close()

	g := &GCS{Bucket: "bkt", Object: Object, Endpoint: srv.URL, Client: srv.Client()}
	ctx := ctxT(t)
	if _, _, err := g.Get(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get on empty = %v", err)
	}
	if err := g.Put(ctx, Record{Instance: "a", State: StateActive}, 0); err != nil {
		t.Fatal(err)
	}
	rec, g1, err := g.Get(ctx)
	if err != nil || rec.Instance != "a" || g1 != 10 {
		t.Fatalf("Get = %+v %d %v", rec, g1, err)
	}
	if err := g.Put(ctx, Record{Instance: "b"}, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale Put = %v, want ErrConflict", err)
	}
	if err := g.Put(ctx, Record{Instance: "b"}, g1); err != nil {
		t.Fatal(err)
	}
}
