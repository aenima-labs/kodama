package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestInflightDrainWaitsThenTurnsAway(t *testing.T) {
	var open inflight
	entered, release := make(chan struct{}), make(chan struct{})
	h := open.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
	}))
	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	<-entered

	if open.drain(50 * time.Millisecond) {
		t.Fatal("drain reported done with a request open")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("after drain: %d, want 503", rec.Code)
	}
	close(release)
	if !open.drain(time.Second) {
		t.Fatal("drain did not finish after the request returned")
	}
}
