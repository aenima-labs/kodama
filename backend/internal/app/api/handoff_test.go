package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestHandoffQRLoginFlow(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	cfg := &config.Config{Auth: config.AuthConfig{DonorToken: "dev-donor-token"}}
	prev := requestAuth
	bindRequestAuth(cfg, db, nil)
	t.Cleanup(func() { requestAuth = prev })

	mux := http.NewServeMux()
	registerHandoffRoutes(mux, cfg, db)
	srv := httptest.NewServer(withCORS(mux))
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff", nil)
	req.Header.Set("Origin", "https://donor.kodama.house")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/handoff status %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://donor.kodama.house" {
		t.Fatalf("CORS Allow-Origin = %q", got)
	}
	var start struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&start); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if start.ID == "" || len(start.Code) != 8 {
		t.Fatalf("start = %+v", start)
	}

	poll := func() map[string]any {
		t.Helper()
		r, err := http.Get(srv.URL + "/v1/handoff/" + start.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET status %d", r.StatusCode)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	if got := poll()["status"]; got != "pending" {
		t.Fatalf("before complete status = %v", got)
	}

	unauth, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff/"+start.Code+"/complete", nil)
	unauthResp, err := http.DefaultClient.Do(unauth)
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("complete without bearer = %d, want 401", unauthResp.StatusCode)
	}

	complete, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff/"+start.Code+"/complete", nil)
	complete.Header.Set("Authorization", "Bearer dev-donor-token")
	completeResp, err := http.DefaultClient.Do(complete)
	if err != nil {
		t.Fatal(err)
	}
	completeResp.Body.Close()
	if completeResp.StatusCode != http.StatusNoContent {
		t.Fatalf("complete status = %d, want 204", completeResp.StatusCode)
	}

	first := poll()
	if first["status"] != "completed" {
		t.Fatalf("after complete status = %v", first["status"])
	}
	token, _ := first["token"].(string)
	if token == "" {
		t.Fatal("expected device token once")
	}

	second := poll()
	if second["status"] != "consumed" {
		t.Fatalf("second poll status = %v, want consumed", second["status"])
	}
	if _, ok := second["token"]; ok {
		t.Fatal("token must not be returned twice")
	}

	role, err := data.LookupDeviceTokenRole(context.Background(), db, token)
	if err != nil || role != "donor" {
		t.Fatalf("device token role = %q err=%v", role, err)
	}
	if first["role"] != "donor" {
		t.Fatalf("issued role = %v, want donor", first["role"])
	}
}

func TestHandoffListenerRole(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	cfg := &config.Config{Auth: config.AuthConfig{
		DonorToken:    "dev-donor-token",
		ListenerToken: "dev-listener-token",
	}}
	prev := requestAuth
	bindRequestAuth(cfg, db, nil)
	t.Cleanup(func() { requestAuth = prev })

	mux := http.NewServeMux()
	registerHandoffRoutes(mux, cfg, db)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	startReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff",
		strings.NewReader(`{"role":"listener"}`))
	startReq.Header.Set("Content-Type", "application/json")
	startResp, err := http.DefaultClient.Do(startReq)
	if err != nil {
		t.Fatal(err)
	}
	var start struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	if err := json.NewDecoder(startResp.Body).Decode(&start); err != nil {
		t.Fatal(err)
	}
	startResp.Body.Close()

	// A donor phone cannot approve a listener browser.
	wrong, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff/"+start.Code+"/complete", nil)
	wrong.Header.Set("Authorization", "Bearer dev-donor-token")
	wrongResp, err := http.DefaultClient.Do(wrong)
	if err != nil {
		t.Fatal(err)
	}
	wrongResp.Body.Close()
	if wrongResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("donor approving listener = %d, want 401", wrongResp.StatusCode)
	}

	ok, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/handoff/"+start.Code+"/complete", bytes.NewReader(nil))
	ok.Header.Set("Authorization", "Bearer dev-listener-token")
	okResp, err := http.DefaultClient.Do(ok)
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusNoContent {
		t.Fatalf("listener complete = %d, want 204", okResp.StatusCode)
	}

	poll, err := http.Get(srv.URL + "/v1/handoff/" + start.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer poll.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(poll.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "completed" || body["role"] != "listener" || body["token"] == "" {
		t.Fatalf("poll = %v", body)
	}
	role, err := data.LookupDeviceTokenRole(context.Background(), db, body["token"].(string))
	if err != nil || role != "listener" {
		t.Fatalf("stored role = %q err=%v", role, err)
	}
}
