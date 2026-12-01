package busy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func testHolder() (*Holder, *clock) {
	h := New()
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	h.now = c.now
	h.tail = time.Minute
	return h, c
}

func TestHoldActiveUntilTailAfterLastRelease(t *testing.T) {
	h, c := testHolder()
	if h.Active() {
		t.Fatal("new holder is active")
	}
	a := h.Hold("voice")
	b := h.Hold("memorizer")
	a()
	a() // a second call releases nothing
	if !h.Active() {
		t.Fatal("inactive while memorizer is held")
	}
	b()
	c.add(59 * time.Second)
	if !h.Active() {
		t.Fatal("inactive inside the tail")
	}
	c.add(2 * time.Second)
	if h.Active() {
		t.Fatal("active after the tail")
	}
	if got := h.reasonList(); got != "" {
		t.Fatalf("reasons left after release: %q", got)
	}
}

func TestHandlerRefusesWithoutSecret(t *testing.T) {
	h, _ := testHolder()
	defer h.Hold("voice")()
	for _, secret := range []string{"", "wrong"} {
		req := httptest.NewRequest(http.MethodGet, Path, nil)
		if secret != "" {
			req.Header.Set(Header, secret)
		}
		rec := httptest.NewRecorder()
		h.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("secret %q: got %d, want 404", secret, rec.Code)
		}
	}
}

func TestHandlerReturnsWhenIdle(t *testing.T) {
	h, c := testHolder()
	release := h.Hold("voice")
	req := httptest.NewRequest(http.MethodGet, Path, nil)
	req.Header.Set(Header, h.secret)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("hold returned while work is held")
	case <-time.After(1500 * time.Millisecond):
	}
	release()
	c.add(2 * time.Minute)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("hold still open after the work ended")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204", rec.Code)
	}
}

func TestHandlerEndsAfterHoldFor(t *testing.T) {
	h, _ := testHolder()
	h.holdFor = 100 * time.Millisecond
	defer h.Hold("voice")()
	req := httptest.NewRequest(http.MethodGet, Path, nil)
	req.Header.Set(Header, h.secret)
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204", rec.Code)
	}
}

// Run keeps a request in flight while work is held, reopens before a hold
// ends, and sends nothing while idle.
func TestRunKeepsARequestInFlight(t *testing.T) {
	h, c := testHolder()
	h.holdFor = 300 * time.Millisecond
	h.reopen = 200 * time.Millisecond
	h.retry = 50 * time.Millisecond

	var inFlight, maxInFlight, total atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		total.Add(1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		h.Handler().ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx, srv.URL+Path, srv.Client())

	time.Sleep(200 * time.Millisecond)
	if total.Load() != 0 {
		t.Fatalf("idle holder sent %d requests", total.Load())
	}

	release := h.Hold("voice")
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if total.Load() > 0 && inFlight.Load() == 0 {
			t.Fatal("no hold request in flight while work is held")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if total.Load() < 3 {
		t.Fatalf("only %d hold requests in a second; want them reopened", total.Load())
	}
	if maxInFlight.Load() < 2 {
		t.Fatal("holds never overlapped; the next must open before the current one ends")
	}

	release()
	c.add(2 * time.Minute)
	time.Sleep(1500 * time.Millisecond) // the open hold notices within a second
	if inFlight.Load() != 0 {
		t.Fatal("hold request still open after the work ended")
	}
	before := total.Load()
	time.Sleep(300 * time.Millisecond)
	if total.Load() != before {
		t.Fatal("idle holder kept sending requests")
	}
}

func TestRunBacksOffWhenRoutedElsewhere(t *testing.T) {
	h, _ := testHolder()
	h.retry = 200 * time.Millisecond
	var total atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total.Add(1)
		http.NotFound(w, r) // another instance: wrong secret
	}))
	defer srv.Close()
	defer h.Hold("voice")()

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	h.Run(ctx, srv.URL+Path, srv.Client())
	if n := total.Load(); n > 3 {
		t.Fatalf("%d requests in 500 ms; want a pause after each 404", n)
	}
}

func TestSelfURLOverride(t *testing.T) {
	t.Setenv("KODAMA_HOLD_URL", "https://example.test/internal/hold")
	got, err := SelfURL(context.Background())
	if err != nil || got != "https://example.test/internal/hold" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestSelfURLOffCloudRun(t *testing.T) {
	t.Setenv("KODAMA_HOLD_URL", "")
	t.Setenv("K_SERVICE", "")
	got, err := SelfURL(context.Background())
	if err != nil || got != "" {
		t.Fatalf("got %q, %v; want off", got, err)
	}
}
