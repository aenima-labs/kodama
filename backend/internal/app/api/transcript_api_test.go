//go:build sqlite_fts5

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func transcriptAPIFixture(t *testing.T) (*httptest.Server, *data.DB, data.PresenceStore) {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cfg := &config.Config{
		Auth: config.AuthConfig{
			DonorToken:    "dev-donor-token",
			ListenerToken: "dev-listener-token",
		},
	}
	presenceRepo := data.NewPresenceRepo(db)
	mux := http.NewServeMux()
	registerTranscriptRoutes(mux, cfg, presenceRepo, data.NewConversationRepo(db))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, db, presenceRepo
}

func TestGetTranscript_PagesDonationHistory(t *testing.T) {
	srv, db, presenceRepo := transcriptAPIFixture(t)
	ctx := t.Context()
	presenceID, err := presenceRepo.Create(ctx, "Dana", "dana")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	inserts := []struct {
		id, session, text string
		created           int64
	}{
		{"a", "session-old", "one", 100},
		{"b", "session-old", "two", 101},
		{"c", "session-new", "three", 200},
	}
	for _, row := range inserts {
		if _, err := db.Exec(ctx, `
			INSERT INTO conversations (id, session_id, presence_id, mode, role, turn_id, content_text, created_at)
			VALUES (?, ?, ?, 'donation', 'donor', ?, ?, ?)`,
			row.id, row.session, presenceID, "turn-"+row.id, row.text, row.created,
		); err != nil {
			t.Fatalf("insert %s: %v", row.id, err)
		}
	}

	unauth, err := http.Get(srv.URL + "/v1/presences/dana/transcript")
	if err != nil {
		t.Fatal(err)
	}
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token: status %d", unauth.StatusCode)
	}

	listenerReq, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/presences/dana/transcript", nil)
	if err != nil {
		t.Fatal(err)
	}
	listenerReq.Header.Set("Authorization", "Bearer dev-listener-token")
	listenerResp, err := http.DefaultClient.Do(listenerReq)
	if err != nil {
		t.Fatal(err)
	}
	listenerResp.Body.Close()
	if listenerResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("listener token: status %d", listenerResp.StatusCode)
	}

	missing, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/presences/missing/transcript", nil)
	if err != nil {
		t.Fatal(err)
	}
	missing.Header.Set("Authorization", "Bearer dev-donor-token")
	missingResp, err := http.DefaultClient.Do(missing)
	if err != nil {
		t.Fatal(err)
	}
	missingResp.Body.Close()
	if missingResp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown slug: status %d", missingResp.StatusCode)
	}

	first := getTranscript(t, srv, "/v1/presences/dana/transcript?limit=2")
	if first.NextBefore == "" {
		t.Fatal("expected next_before on a full page")
	}
	if len(first.Turns) != 2 || first.Turns[0].ID != "b" || first.Turns[1].ID != "c" {
		t.Fatalf("first page = %+v", first.Turns)
	}
	if first.Turns[1].SessionID != "session-new" || first.Turns[1].Text != "three" || first.Turns[1].Role != "donor" {
		t.Fatalf("newest turn = %+v", first.Turns[1])
	}
	if first.Turns[1].TurnID != "turn-c" {
		t.Fatalf("newest turn_id = %q", first.Turns[1].TurnID)
	}

	older := getTranscript(t, srv, "/v1/presences/dana/transcript?limit=2&before="+first.NextBefore)
	if older.NextBefore != "" {
		t.Fatalf("short page should omit next_before, got %q", older.NextBefore)
	}
	if len(older.Turns) != 1 || older.Turns[0].ID != "a" || older.Turns[0].SessionID != "session-old" {
		t.Fatalf("older page = %+v", older.Turns)
	}
}

func getTranscript(t *testing.T, srv *httptest.Server, path string) transcriptPageJSON {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer dev-donor-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d", path, resp.StatusCode)
	}
	var page transcriptPageJSON
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return page
}
