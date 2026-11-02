package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAllowCORSOrigin(t *testing.T) {
	t.Parallel()
	cases := []struct {
		origin string
		want   bool
	}{
		{"", false},
		{"http://localhost:1234", true},
		{"http://127.0.0.1:8080", true},
		{"https://donor.kodama.house", true},
		{"https://dev.donor.kodama.house", true},
		{"https://listener.kodama.house", true},
		{"https://local.kodama.house:5443", true},
		{"http://local.kodama.house:5443", false},
		{"https://dev.listener.kodama.house", true},
		{"http://listener.kodama.house", false},
		{"http://donor.kodama.house", false},
		{"https://evil.example", false},
	}
	for _, tc := range cases {
		if got := allowCORSOrigin(tc.origin); got != tc.want {
			t.Errorf("allowCORSOrigin(%q) = %v, want %v", tc.origin, got, tc.want)
		}
	}
}

func TestCORSPreflight(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(withCORS(mux))
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/health", nil)
	req.Header.Set("Origin", "http://localhost:5555")
	req.Header.Set("Access-Control-Request-Method", "GET")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5555" {
		t.Errorf("Allow-Origin = %q", got)
	}
	methods := resp.Header.Get("Access-Control-Allow-Methods")
	if !strings.Contains(methods, "PATCH") {
		t.Errorf("Allow-Methods = %q, want PATCH", methods)
	}
	// The family apps send X-Kodama-Client on every call; a browser preflight
	// that does not allow it blocks the whole app.
	headers := resp.Header.Get("Access-Control-Allow-Headers")
	for _, want := range []string{"Authorization", "Content-Type", "X-Kodama-Client"} {
		if !strings.Contains(headers, want) {
			t.Errorf("Allow-Headers = %q, want %s", headers, want)
		}
	}
}
