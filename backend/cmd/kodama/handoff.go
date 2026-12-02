package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/aenimalabs/kodama/internal/handoff"
)

// Hosted only: entrypoint.sh sets these. LITESTREAM_GCS_BUCKET comes from
// Terraform, KODAMA_INSTANCE_ID from `kodama handoff new-id`, and K_REVISION
// from Cloud Run.
const (
	envBucket   = "LITESTREAM_GCS_BUCKET"
	envInstance = "KODAMA_INSTANCE_ID"
	envRevision = "K_REVISION"
)

// handoffSyncWait is how long a fenced instance waits after closing the
// database before it reports released. Litestream syncs the WAL every second.
const handoffSyncWait = 5 * time.Second

// handoffFromEnv returns the store and options, or ok=false when this is not
// a hosted run (no bucket or no instance id).
func handoffFromEnv(ctx context.Context) (handoff.Store, handoff.Options, bool, error) {
	bucket, instance := os.Getenv(envBucket), os.Getenv(envInstance)
	if bucket == "" || instance == "" {
		return nil, handoff.Options{}, false, nil
	}
	s, err := handoff.NewGCS(ctx, bucket)
	if err != nil {
		return nil, handoff.Options{}, false, err
	}
	o := handoff.Options{Instance: instance, Revision: handoff.RevisionNumber(os.Getenv(envRevision))}
	return s, o, true, nil
}

// runHandoff runs `kodama handoff <step>` for entrypoint.sh and returns the
// exit code.
func runHandoff(args []string) int {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if len(args) != 1 || !map[string]bool{"new-id": true, "claim": true, "hold": true, "release": true}[args[0]] {
		fmt.Fprintln(os.Stderr, "usage: kodama handoff new-id|claim|hold|release")
		return 2
	}
	if args[0] == "new-id" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		fmt.Println(hex.EncodeToString(b))
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	s, o, ok, err := handoffFromEnv(ctx)
	if err != nil {
		slog.Error("handoff", "err", err)
		return 1
	}
	if !ok {
		slog.Info("handoff: not configured; skipping", "step", args[0])
		return 0
	}

	switch args[0] {
	case "claim":
		err = handoff.Claim(ctx, s, o)
	case "hold":
		err = handoff.Hold(ctx, s, o)
	case "release":
		err = handoff.Release(ctx, s, o)
	}
	if err != nil {
		slog.Error("handoff "+args[0], "instance", o.Instance, "revision", o.Revision, "err", err)
		return 1
	}
	return 0
}

// serveFenced answers every request with 503 until ctx ends or the watcher
// reports that the instance that took over is gone. /healthz stays 200 so
// Cloud Run does not restart a fenced instance, whose restart would try to
// claim the database back.
func serveFenced(ctx context.Context, port int, watchDone <-chan error) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("fenced\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "kodama is handing over to a new instance", http.StatusServiceUnavailable)
	})
	srv := &http.Server{Addr: ":" + strconv.Itoa(port), Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("fenced server", "err", err)
		}
	}()
	defer func() {
		shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	slog.Info("fenced: database handed over; answering 503 until stopped", "port", port)
	select {
	case <-ctx.Done():
		return nil
	case err := <-watchDone:
		return err
	}
}
