package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
)

// frontDoor owns the HTTP port. It starts listening when the API mounts its
// handler and keeps the port open until the process exits. A fenced instance
// swaps in fencedHandler instead of closing the port: Cloud Run stops an
// instance about 170 ms after a request finds its port closed, and requests
// then wait ~44 s on restarted copies of the old revision (kodama#245).
type frontDoor struct {
	srv     *http.Server
	handler atomic.Pointer[http.Handler]

	mu        sync.Mutex
	listening bool
	fenced    bool
}

func newFrontDoor(cfg *config.Config) *frontDoor {
	f := &frontDoor{}
	f.srv = &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.HTTP.Port),
		Handler:           f,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.HTTP.ReadTimeout(),
		WriteTimeout:      cfg.HTTP.WriteTimeout(),
	}
	return f
}

func (f *frontDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	(*f.handler.Load()).ServeHTTP(w, r)
}

// mount serves h, unless the instance is already fenced.
func (f *frontDoor) mount(h http.Handler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fenced {
		return
	}
	f.set(h)
}

// fence serves fencedHandler from now on; later mounts are ignored.
func (f *frontDoor) fence() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fenced = true
	f.set(fencedHandler())
}

func (f *frontDoor) set(h http.Handler) {
	f.handler.Store(&h)
	if f.listening {
		return
	}
	f.listening = true
	go func() {
		slog.Info("api server starting", "addr", f.srv.Addr)
		if err := f.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("api server error", "err", err)
		}
	}()
}

// shutdown closes the port and waits up to timeout for open requests.
func (f *frontDoor) shutdown(timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = f.srv.Shutdown(ctx)
}

// fencedHandler answers every request with 503 and Retry-After. /healthz
// stays 200 so Cloud Run does not restart a fenced instance, whose restart
// would try to claim the database back.
func fencedHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("fenced\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "kodama is handing over to a new instance", http.StatusServiceUnavailable)
	})
	return mux
}
