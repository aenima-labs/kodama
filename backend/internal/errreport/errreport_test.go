package errreport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/aenimalabs/kodama/internal/buildinfo"
	"github.com/aenimalabs/kodama/internal/config"
)

type recorder struct {
	mu     sync.Mutex
	events []*sentry.Event
}

func (r *recorder) Configure(sentry.ClientOptions)        {}
func (r *recorder) Flush(time.Duration) bool              { return true }
func (r *recorder) FlushWithContext(context.Context) bool { return true }
func (r *recorder) Close()                                {}
func (r *recorder) SendEvent(e *sentry.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *recorder) take(t *testing.T, want int) []*sentry.Event {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.events) != want {
		t.Fatalf("got %d events, want %d", len(r.events), want)
	}
	ev := r.events
	r.events = nil
	return ev
}

// setup starts Sentry with a recording transport and a logger that also
// writes to buf.
func setup(t *testing.T) (*recorder, *slog.Logger, *bytes.Buffer) {
	t.Helper()
	rec := &recorder{}
	transport = rec
	commit := buildinfo.Commit
	buildinfo.Commit = "0123456789abcdef0123456789abcdef01234567"
	t.Cleanup(func() {
		transport = nil
		buildinfo.Commit = commit
		enabled.Store(false)
		sentry.CurrentHub().BindClient(nil)
	})
	if _, err := Init(config.SentryConfig{DSN: "https://key@o1.ingest.de.sentry.io/2"}, "gcp"); err != nil {
		t.Fatal(err)
	}
	buf := &bytes.Buffer{}
	return rec, slog.New(Handler(slog.NewJSONHandler(buf, nil))), buf
}

func TestOffWithoutDSN(t *testing.T) {
	flush, err := Init(config.SentryConfig{}, "gcp")
	if err != nil {
		t.Fatal(err)
	}
	flush()
	next := slog.NewTextHandler(&bytes.Buffer{}, nil)
	if Handler(next) != slog.Handler(next) {
		t.Error("Handler wrapped next without a DSN")
	}
	h := http.NotFoundHandler()
	if fmt.Sprint(Middleware(h)) != fmt.Sprint(h) {
		t.Error("Middleware wrapped the handler without a DSN")
	}
	CaptureError("stopped", errors.New("boom")) // must not panic
}

func TestErrorLogSendsOnlyMessageErrorAndIDs(t *testing.T) {
	rec, log, buf := setup(t)

	log.Info("turn started", "session_id", "s-1")
	rec.take(t, 0)

	log.Error("turn processing error",
		"session_id", "s-1",
		"presence", "donor-aina",
		"transcript", "my mother's maiden name",
		"prompt", "You are Aina",
		"err", fmt.Errorf("llm: %w", errors.New("rate limited")),
	)
	ev := rec.take(t, 1)[0]

	if ev.Message != "turn processing error" {
		t.Errorf("message %q", ev.Message)
	}
	if ev.Release != "0123456789abcdef0123456789abcdef01234567" || ev.Environment != "gcp" {
		t.Errorf("release %q environment %q", ev.Release, ev.Environment)
	}
	if len(ev.Fingerprint) != 1 || ev.Fingerprint[0] != "turn processing error" {
		t.Errorf("fingerprint %v", ev.Fingerprint)
	}
	if len(ev.Exception) != 1 || ev.Exception[0].Value != "llm: rate limited" {
		t.Fatalf("exception %+v", ev.Exception)
	}
	want := map[string]string{"session_id": "s-1", "presence": "donor-aina", "error_type": "*fmt.wrapError"}
	for k, v := range want {
		if ev.Tags[k] != v {
			t.Errorf("tag %s = %q, want %q", k, ev.Tags[k], v)
		}
	}
	for k := range ev.Tags {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected tag %s", k)
		}
	}
	frames := ev.Exception[0].Stacktrace.Frames
	if top := frames[len(frames)-1]; top.Function != "TestErrorLogSendsOnlyMessageErrorAndIDs" {
		t.Errorf("top frame %s.%s, want the test", top.Module, top.Function)
	}
	// The local log still has everything.
	if !strings.Contains(buf.String(), "maiden name") || !strings.Contains(buf.String(), "turn started") {
		t.Errorf("next handler lost records: %s", buf)
	}
}

func TestWithAttrsAndGroups(t *testing.T) {
	rec, log, _ := setup(t)

	log.With("session", "s-2").Error("persist turn", "err", errors.New("disk full"))
	if ev := rec.take(t, 1)[0]; ev.Tags["session"] != "s-2" {
		t.Errorf("tags %v", ev.Tags)
	}

	log.WithGroup("req").Error("proxy", "path", "/v1/x", "err", "plain text")
	ev := rec.take(t, 1)[0]
	if _, ok := ev.Tags["path"]; ok {
		t.Errorf("grouped attribute sent as tag: %v", ev.Tags)
	}
	if ev.Exception[0].Value != "" {
		t.Errorf("grouped err sent: %q", ev.Exception[0].Value)
	}
}

func TestLongErrorIsTruncated(t *testing.T) {
	rec, log, _ := setup(t)
	log.Error("decode", "err", errors.New(strings.Repeat("ä", 400)))
	v := rec.take(t, 1)[0].Exception[0].Value
	if len(v) > maxErrorText+len("…") || !strings.HasSuffix(v, "…") {
		t.Errorf("value not truncated: %d bytes", len(v))
	}
	if !strings.HasPrefix(v, "ää") || strings.ContainsRune(v, '�') {
		t.Errorf("value cut inside a rune")
	}
}

func TestMiddlewareReportsPanicAndPanicsAgain(t *testing.T) {
	rec, _, _ := setup(t)
	h := Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("nil map")
	}))
	req := httptest.NewRequest("POST", "/v1/sessions/s-3/turns?token=secret", strings.NewReader(`{"text":"hello"}`))
	req.Header.Set("Authorization", "Bearer secret")
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Middleware swallowed the panic")
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()
	ev := rec.take(t, 1)[0]
	if ev.Tags["http.path"] != "/v1/sessions/s-3/turns" || ev.Tags["http.method"] != "POST" {
		t.Errorf("tags %v", ev.Tags)
	}
	if ev.Request != nil && (ev.Request.Data != "" || ev.Request.QueryString != "" || len(ev.Request.Headers) > 0) {
		t.Errorf("request data sent: %+v", ev.Request)
	}
}

// at stops the repeat cap's clock; the returned function moves it on.
func at(t *testing.T) (advance func(time.Duration)) {
	t.Helper()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clock = func() time.Time { return now }
	t.Cleanup(func() { clock = time.Now })
	return func(d time.Duration) { now = now.Add(d) }
}

func TestRepeatsAreSentOncePerHour(t *testing.T) {
	advance := at(t)
	rec, log, buf := setup(t)
	embed := func(id string) {
		log.Error("embed dropped", "session_id", id, "err", errors.New("too long"))
	}

	embed("a")
	embed("b")
	advance(repeatWindow - time.Second)
	embed("c")
	if first := rec.take(t, 1)[0]; first.Tags["session_id"] != "a" || first.Tags["repeats_held_back"] != "" {
		t.Errorf("first event tags %v", first.Tags)
	}
	// Another error is not held back.
	log.Error("persist turn", "err", errors.New("disk full"))
	rec.take(t, 1)

	advance(time.Second)
	embed("d")
	if ev := rec.take(t, 1)[0]; ev.Tags["session_id"] != "d" || ev.Tags["repeats_held_back"] != "2" {
		t.Errorf("tags after an hour %v", ev.Tags)
	}
	// The local log still has every line.
	if n := strings.Count(buf.String(), "embed dropped"); n != 4 {
		t.Errorf("next handler got %d lines, want 4", n)
	}
}

func TestRepeatedPanicsAreSentOncePerHour(t *testing.T) {
	advance := at(t)
	rec, _, _ := setup(t)
	h := Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/text" {
			panic("bad turn " + r.URL.RawQuery + strings.Repeat("x", 2*maxErrorText))
		}
		var m map[string]int
		m[r.URL.RawQuery] = 1 //nolint:staticcheck // the panic is the point
	}))
	serve := func(target string) {
		defer func() { _ = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", target, nil))
	}

	serve("/text?one")
	serve("/text?two") // another text from the same line
	ev := rec.take(t, 1)[0]
	if exc := ev.Exception[0]; exc.Stacktrace == nil || !strings.HasPrefix(exc.Value, "bad turn one") || len(exc.Value) > maxErrorText+len("…") {
		t.Errorf("panic text not sent truncated with a stack: %+v", exc)
	}
	serve("/map?one") // another line
	serve("/map?two")
	rec.take(t, 1)

	advance(repeatWindow)
	serve("/text?three")
	if ev := rec.take(t, 1)[0]; ev.Tags["repeats_held_back"] != "1" {
		t.Errorf("tags after an hour %v", ev.Tags)
	}
}

func TestScrubDropsRequestDataAndUser(t *testing.T) {
	ev := &sentry.Event{
		Request: &sentry.Request{
			Method:      "POST",
			URL:         "https://api.example/v1/turns?token=secret",
			Data:        `{"text":"hello"}`,
			QueryString: "token=secret",
			Cookies:     "session=abc",
			Headers:     map[string]string{"Authorization": "Bearer secret"},
			Env:         map[string]string{"REMOTE_ADDR": "1.2.3.4"},
		},
		User:        sentry.User{ID: "listener-1", IPAddress: "1.2.3.4"},
		Breadcrumbs: []*sentry.Breadcrumb{{Message: "transcript"}},
	}
	got := scrub(ev, nil)
	want := sentry.Request{Method: "POST", URL: "https://api.example/v1/turns"}
	if !reflect.DeepEqual(*got.Request, want) {
		t.Errorf("request %+v", got.Request)
	}
	if !reflect.DeepEqual(got.User, sentry.User{}) || got.Breadcrumbs != nil {
		t.Errorf("user %+v breadcrumbs %v", got.User, got.Breadcrumbs)
	}
}
