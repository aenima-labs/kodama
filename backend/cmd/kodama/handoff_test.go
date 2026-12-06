package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/handoff"
)

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestFrontDoorKeepsPortOpenWhenFenced(t *testing.T) {
	cfg := &config.Config{}
	cfg.HTTP.Port = freePort(t)
	front := newFrontDoor(cfg)
	defer front.shutdown(time.Second)
	front.mount(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("api"))
	}))

	base := "http://127.0.0.1:" + strconv.Itoa(cfg.HTTP.Port)
	get := func(path string) (*http.Response, string) {
		t.Helper()
		var resp *http.Response
		var err error
		for i := 0; i < 50; i++ {
			if resp, err = http.Get(base + path); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}

	if resp, body := get("/v1/sessions"); resp.StatusCode != http.StatusOK || body != "api" {
		t.Fatalf("before fence: %d %q", resp.StatusCode, body)
	}
	front.fence()
	// A late mount (the API finishing boot after the fence) must not win.
	front.mount(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("api"))
	}))
	if resp, _ := get("/healthz"); resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz = %d, want 200 (a failing probe would restart the fenced instance)", resp.StatusCode)
	}
	if resp, _ := get("/v1/sessions"); resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("/v1/sessions = %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

func TestWaitFencedReturnsWhenOwnerGone(t *testing.T) {
	watchDone := make(chan error, 1)
	watchDone <- handoff.ErrOwnerGone
	if err := waitFenced(context.Background(), watchDone); !errors.Is(err, handoff.ErrOwnerGone) {
		t.Fatalf("waitFenced = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitFenced(ctx, make(chan error)); err != nil {
		t.Fatalf("waitFenced after cancel = %v", err)
	}
}

func TestHandoffSkipsWithoutHostedEnv(t *testing.T) {
	t.Setenv(envBucket, "")
	t.Setenv(envInstance, "")
	for _, step := range []string{"claim", "hold", "release"} {
		if code := runHandoff([]string{step}); code != 0 {
			t.Errorf("handoff %s without env = %d, want 0", step, code)
		}
	}
	if code := runHandoff([]string{"bogus"}); code == 0 {
		t.Error("unknown step accepted")
	}
}
