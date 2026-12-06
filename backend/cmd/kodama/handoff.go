package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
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
// database before it reports released. Litestream 0.3.13 reads the WAL every
// second and uploads at most once a second, so the last frames reach the
// replica within about 2 s plus the upload.
const handoffSyncWait = 3 * time.Second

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

// waitFenced keeps a fenced instance up, its front door answering 503, until
// ctx ends or the watcher reports that the instance that took over is gone.
func waitFenced(ctx context.Context, watchDone <-chan error) error {
	slog.Info("fenced: database handed over; answering 503 until stopped")
	select {
	case <-ctx.Done():
		return nil
	case err := <-watchDone:
		return err
	}
}
