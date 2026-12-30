// Package errreport sends the Go services' error logs and HTTP handler
// panics to Sentry. With no DSN configured it does nothing.
//
// What leaves the process is deliberately small: the log message (a static
// string at every call site), the logged error's type and text (truncated),
// the stack of the log call, and the ID attributes in tagKeys. Every other
// log attribute stays in Cloud Logging. Events carry no request bodies,
// query strings, cookies, headers or user, because those can hold
// transcript, memorome or prompt text, or credentials.
//
// The free plan has 5k errors a month, so a repeating error is sent once an
// hour per process: for a logged error that is one message, for a panic one
// type at one line. Cloud Logging still has every line.
package errreport

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/getsentry/sentry-go"

	"github.com/aenimalabs/kodama/internal/buildinfo"
	"github.com/aenimalabs/kodama/internal/config"
)

// tagKeys are the log attributes sent as Sentry tags: opaque IDs, presence
// slugs and route paths. Anything else, such as text, prompts or payloads,
// is never sent.
var tagKeys = map[string]bool{
	"session_id": true,
	"session":    true,
	"turn_id":    true,
	"presence":   true,
	"slug":       true,
	"path":       true,
	"hook":       true,
	"instance":   true,
	"revision":   true,
}

const (
	ownFile      = "internal/errreport/errreport.go"
	maxErrorText = 500
	maxTagValue  = 200
	flushTimeout = 2 * time.Second
	repeatWindow = time.Hour
)

var enabled atomic.Bool

// transport replaces Sentry's HTTP transport in tests.
var transport sentry.Transport

// clock tells the repeat cap the time; tests replace it.
var clock = time.Now

// Init starts the Sentry client for service when cfg has a DSN. The release
// is the commit the binary was built from, the name deploy.yml gives the
// Sentry release. Call the returned function before the process exits so
// queued events are sent.
func Init(cfg config.SentryConfig, fallbackEnv string) (flush func(), err error) {
	if cfg.DSN == "" {
		return func() {}, nil
	}
	env := cfg.Environment
	if env == "" {
		env = fallbackEnv
	}
	release := ""
	if buildinfo.Commit != "" && buildinfo.Commit != "unknown" {
		release = buildinfo.Commit
	}
	err = sentry.Init(sentry.ClientOptions{
		Dsn:              cfg.DSN,
		Environment:      env,
		Release:          release,
		SendDefaultPII:   false, //nolint:staticcheck // deprecated, but keep saying no explicitly
		EnableTracing:    false,
		AttachStacktrace: false,
		BeforeSend:       (&repeats{last: map[string]*lastSent{}}).beforeSend,
		Transport:        transport,
	})
	if err != nil {
		return func() {}, fmt.Errorf("sentry init: %w", err)
	}
	enabled.Store(true)
	return func() { sentry.Flush(flushTimeout) }, nil
}

// Handler wraps next so that records at error level are also sent to
// Sentry. Without Init it returns next unchanged.
func Handler(next slog.Handler) slog.Handler {
	if !enabled.Load() {
		return next
	}
	return &handler{next: next}
}

// Middleware reports a panic in an HTTP handler to Sentry, then re-panics
// so net/http handles it as before. Without Init it returns next unchanged.
func Middleware(next http.Handler) http.Handler {
	if !enabled.Load() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec != http.ErrAbortHandler {
				// Only an error gets a stack trace, which the repeat
				// cap needs to tell panics apart.
				reported, ok := rec.(error)
				if !ok {
					reported = panicError(fmt.Sprint(rec))
				}
				hub := sentry.CurrentHub().Clone()
				hub.WithScope(func(s *sentry.Scope) {
					s.SetTag("http.method", r.Method)
					s.SetTag("http.path", truncate(r.URL.Path, maxTagValue))
					hub.RecoverWithContext(r.Context(), reported)
				})
			}
			panic(rec)
		}()
		next.ServeHTTP(w, r)
	})
}

// CaptureError reports err with message as its title. For errors that end a
// process, where no slog.Error call precedes the exit.
func CaptureError(message string, err error) {
	if !enabled.Load() || err == nil {
		return
	}
	sentry.CaptureEvent(newEvent(message, err, nil))
}

type handler struct {
	next  slog.Handler
	attrs []slog.Attr // from WithAttrs outside any group
	group bool        // attributes added after WithGroup are not tags
}

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelError || h.next.Enabled(ctx, l)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		h.capture(r)
	}
	if h.next.Enabled(ctx, r.Level) {
		return h.next.Handle(ctx, r)
	}
	return nil
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := &handler{next: h.next.WithAttrs(attrs), attrs: h.attrs, group: h.group}
	if !h.group {
		c.attrs = append(append([]slog.Attr{}, h.attrs...), attrs...)
	}
	return c
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{next: h.next.WithGroup(name), attrs: h.attrs, group: true}
}

func (h *handler) capture(r slog.Record) {
	var err error
	var errText string
	tags := map[string]string{}
	visit := func(a slog.Attr) {
		v := a.Value.Resolve()
		switch {
		case a.Key == "err" || a.Key == "error":
			if e, ok := v.Any().(error); ok {
				err = e
			} else {
				errText = v.String()
			}
		case tagKeys[a.Key] && v.Kind() != slog.KindGroup:
			tags[a.Key] = truncate(v.String(), maxTagValue)
		}
	}
	for _, a := range h.attrs {
		visit(a)
	}
	if !h.group {
		r.Attrs(func(a slog.Attr) bool { visit(a); return true })
	}
	if err == nil && errText != "" {
		err = textError(errText)
	}
	sentry.CaptureEvent(newEvent(r.Message, err, tags))
}

func newEvent(message string, err error, tags map[string]string) *sentry.Event {
	ev := sentry.NewEvent()
	ev.Level = sentry.LevelError
	ev.Message = message
	// One issue per call site: error texts vary (IDs, addresses), the
	// message at the call site does not.
	ev.Fingerprint = []string{message}
	if tags == nil {
		tags = map[string]string{}
	}
	exc := sentry.Exception{Type: message, Stacktrace: callerStack()}
	if err != nil {
		exc.Value = truncate(err.Error(), maxErrorText)
		tags["error_type"] = reflect.TypeOf(err).String()
	}
	ev.Tags = tags
	ev.Exception = []sentry.Exception{exc}
	return ev
}

// callerStack is the stack of the code that logged, without the frames of
// log/slog and this package.
func callerStack() *sentry.Stacktrace {
	st := sentry.NewStacktrace()
	if st == nil {
		return nil
	}
	frames := st.Frames[:0]
	for _, f := range st.Frames {
		if f.Module == "log/slog" || isOwnFrame(f) {
			continue
		}
		frames = append(frames, f)
	}
	st.Frames = frames
	return st
}

// isOwnFrame reports whether f is in this file.
func isOwnFrame(f sentry.Frame) bool {
	// -trimpath builds have no AbsPath and a module-relative Filename.
	return strings.HasSuffix(f.AbsPath, ownFile) || strings.HasSuffix(f.Filename, ownFile)
}

// repeats holds back an error that was sent less than repeatWindow ago.
type repeats struct {
	mu   sync.Mutex
	last map[string]*lastSent // by repeatKey, so bounded by the call sites
}

type lastSent struct {
	at   time.Time
	held int // repeats held back since
}

// beforeSend is the last stop of every event.
func (rs *repeats) beforeSend(ev *sentry.Event, hint *sentry.EventHint) *sentry.Event {
	held, ok := rs.allow(repeatKey(ev))
	if !ok {
		return nil
	}
	if held > 0 {
		if ev.Tags == nil {
			ev.Tags = map[string]string{}
		}
		ev.Tags["repeats_held_back"] = strconv.Itoa(held)
	}
	return scrub(ev, hint)
}

// allow reports whether the error with key may be sent now, and if so how
// many repeats were held back since it was last sent.
func (rs *repeats) allow(key string) (held int, ok bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	now := clock()
	l := rs.last[key]
	if l == nil {
		rs.last[key] = &lastSent{at: now}
		return 0, true
	}
	if now.Sub(l.at) < repeatWindow {
		l.held++
		return 0, false
	}
	held = l.held
	l.at, l.held = now, 0
	return held, true
}

// repeatKey is what makes two events the same error: for a logged error its
// message, which is also its Sentry issue; for a panic its type and the line
// it came from, whatever its text says.
func repeatKey(ev *sentry.Event) string {
	if len(ev.Fingerprint) > 0 {
		return ev.Fingerprint[0]
	}
	if n := len(ev.Exception); n > 0 && ev.Exception[n-1].Stacktrace != nil {
		exc := ev.Exception[n-1]
		frames := exc.Stacktrace.Frames
		for i := len(frames) - 1; i >= 0; i-- {
			if f := frames[i]; !isOwnFrame(f) {
				return fmt.Sprintf("panic %s %s.%s:%d", exc.Type, f.Module, f.Function, f.Lineno)
			}
		}
	}
	return ev.Message
}

// scrub drops request data, headers, cookies, user and breadcrumbs from
// every event and truncates error texts, including those of the panics
// Middleware reports.
func scrub(ev *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	if ev.Request != nil {
		ev.Request = &sentry.Request{Method: ev.Request.Method, URL: stripQuery(ev.Request.URL)}
	}
	ev.User = sentry.User{}
	ev.Breadcrumbs = nil
	for i := range ev.Exception {
		ev.Exception[i].Value = truncate(ev.Exception[i].Value, maxErrorText)
	}
	return ev
}

func stripQuery(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}

// truncate cuts s to at most n bytes on a rune boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

type textError string

func (e textError) Error() string { return string(e) }

// panicError is the value of a panic that was not an error.
type panicError string

func (e panicError) Error() string { return string(e) }
