package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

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

func TestServeFencedAnswers503AndExitsWhenOwnerGone(t *testing.T) {
	port := freePort(t)
	watchDone := make(chan error, 1)
	done := make(chan error, 1)
	go func() { done <- serveFenced(context.Background(), port, watchDone) }()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		if resp, err = http.Get(base + "/healthz"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz = %d, want 200 (a failing probe would restart the fenced instance)", resp.StatusCode)
	}
	resp, err = http.Get(base + "/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("/v1/sessions = %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	watchDone <- handoff.ErrOwnerGone
	select {
	case err := <-done:
		if !errors.Is(err, handoff.ErrOwnerGone) {
			t.Fatalf("serveFenced = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serveFenced did not return")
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
