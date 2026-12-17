// Package busy keeps a Cloud Run instance running while it works outside
// any HTTP request.
//
// kodama-api scales to zero. Cloud Run keeps an instance only while it has
// requests in flight, and stops an idle one within 15 minutes, even with CPU
// always allocated. Much of kodama-api's work is not a request: during a
// voice session the agent talks to LiveKit and the app sends no HTTP, and
// the memorizer and embed jobs run after the session has ended.
//
// Such work calls Hold and releases it when done. While anything is held,
// and for a short tail after, Run keeps one request open to the instance's
// own URL. kodama-api runs at most one instance, so that request lands on
// this instance and Cloud Run counts it as busy.
package busy

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/compute/metadata"
)

// Path is the hold endpoint. It answers 404 to any caller without this
// process's secret, so only the instance itself can keep itself running.
const Path = "/internal/hold"

// Header carries the per-process secret on hold requests.
const Header = "X-Kodama-Hold"

const (
	// holdFor is how long one hold request stays open. Cloud Run ends a
	// request after the service timeout (300 s).
	holdFor = 4 * time.Minute
	// reopen opens the next hold before the current one ends, so there is
	// never a moment without a request in flight.
	reopen = 3 * time.Minute
	// tail keeps the instance after the last release: Litestream syncs its
	// last write within a second, and a session's end hands over to the
	// memorizer through JetStream a moment later.
	tail = time.Minute
	// retry is the wait after a hold request that failed or was routed
	// elsewhere (another revision during a deploy answers 404).
	retry = 15 * time.Second
)

// Holder counts work in progress. The zero value is not usable; use New.
type Holder struct {
	secret  string
	tail    time.Duration
	holdFor time.Duration
	reopen  time.Duration
	retry   time.Duration
	now     func() time.Time

	mu      sync.Mutex
	n       int
	until   time.Time
	reasons map[string]int
	wake    chan struct{}
}

// New returns a Holder with a fresh secret.
func New() *Holder {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("busy: random secret: %v", err))
	}
	return &Holder{
		secret:  hex.EncodeToString(b),
		tail:    tail,
		holdFor: holdFor,
		reopen:  reopen,
		retry:   retry,
		now:     time.Now,
		reasons: map[string]int{},
		wake:    make(chan struct{}, 1),
	}
}

// Default is the process-wide Holder that Hold, Handler and Run use.
var Default = New()

// Hold marks work in progress until the returned func is called. Calling
// it more than once releases once.
func Hold(reason string) (release func()) { return Default.Hold(reason) }

// Hold marks work in progress until the returned func is called.
func (h *Holder) Hold(reason string) (release func()) {
	h.mu.Lock()
	h.n++
	h.reasons[reason]++
	if h.n == 1 {
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.n--
			if h.reasons[reason]--; h.reasons[reason] <= 0 {
				delete(h.reasons, reason)
			}
			if h.n == 0 {
				h.until = h.now().Add(h.tail)
			}
		})
	}
}

// Active reports whether work is held, or was released less than the tail ago.
func (h *Holder) Active() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n > 0 || h.now().Before(h.until)
}

// reasonList names what is held, for the log.
func (h *Holder) reasonList() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.reasons))
	for r, n := range h.reasons {
		out = append(out, fmt.Sprintf("%s×%d", r, n))
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// Handler serves Path. A request with the secret stays open until the
// holder goes idle or holdFor passes; anything else gets 404.
func Handler() http.Handler { return Default.Handler() }

// Handler serves Path for h.
func (h *Holder) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(Header)), []byte(h.secret)) != 1 {
			http.NotFound(w, r)
			return
		}
		// The server's write timeout is shorter than a hold.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(h.holdFor + 30*time.Second))
		end := time.NewTimer(h.holdFor)
		defer end.Stop()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-end.C:
				w.WriteHeader(http.StatusNoContent)
				return
			case <-tick.C:
				if !h.Active() {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
	})
}

// Run keeps a hold request open to url while h is active, and returns when
// ctx ends. An empty url turns it off (laptop, tests).
func Run(ctx context.Context, url string) { Default.Run(ctx, url, nil) }

// Run keeps a hold request open to url while h is active.
func (h *Holder) Run(ctx context.Context, url string, client *http.Client) {
	if url == "" {
		return
	}
	if client == nil {
		client = &http.Client{Timeout: h.holdFor + time.Minute}
	}
	slog.Info("busy: instance hold ready", "url", url)
	holding := false
	for {
		if !h.Active() {
			if holding {
				slog.Info("busy: idle; Cloud Run may stop this instance")
				holding = false
			}
			select {
			case <-ctx.Done():
				return
			case <-h.wake:
			}
			continue
		}
		if !holding {
			slog.Info("busy: holding the instance", "work", h.reasonList())
			holding = true
		}
		done := make(chan error, 1)
		go func() { done <- h.request(ctx, client, url) }()
		select {
		case <-ctx.Done():
			return
		case err := <-done:
			if err != nil {
				slog.Warn("busy: hold request failed", "err", err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(h.retry):
				}
			}
		case <-time.After(h.reopen):
		}
	}
}

func (h *Holder) request(ctx context.Context, client *http.Client, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set(Header, h.secret)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("hold answered %s (another instance?)", resp.Status)
	}
	return nil
}

// SelfURL is this Cloud Run service's own hold URL: its deterministic
// run.app address, from K_SERVICE and the metadata server. KODAMA_HOLD_URL
// overrides it. Off Cloud Run it returns "".
func SelfURL(ctx context.Context) (string, error) {
	if v := os.Getenv("KODAMA_HOLD_URL"); v != "" {
		return v, nil
	}
	service := os.Getenv("K_SERVICE")
	if service == "" {
		return "", nil
	}
	number, err := metadata.NumericProjectIDWithContext(ctx)
	if err != nil {
		return "", fmt.Errorf("busy: project number: %w", err)
	}
	// "projects/<number>/regions/<region>"
	region, err := metadata.GetWithContext(ctx, "instance/region")
	if err != nil {
		return "", fmt.Errorf("busy: region: %w", err)
	}
	region = path.Base(strings.TrimSpace(region))
	if region == "" || region == "." {
		return "", errors.New("busy: empty region from the metadata server")
	}
	return fmt.Sprintf("https://%s-%s.%s.run.app%s", service, number, region, Path), nil
}
