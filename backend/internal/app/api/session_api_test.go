//go:build sqlite_fts5

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func sessionAPIFixture(t *testing.T) (*httptest.Server, *data.DB, data.SessionStore, data.PresenceStore) {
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
			EvalToken:     "dev-eval-token",
		},
		LK: config.LKConfig{
			URL:       "ws://localhost:7880",
			APIKey:    "devkey",
			APISecret: "devsecret",
		},
	}
	presenceRepo := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)
	mux := http.NewServeMux()
	registerSessionRoutes(mux, cfg, db, sessions, presenceRepo, nil)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, db, sessions, presenceRepo
}

func getSession(t *testing.T, srv *httptest.Server, token, id string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/sessions/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestGetSession_Unauthorized(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := sessionAPIFixture(t)
	tests := map[string]string{
		"missing":     "",
		"wrong_token": "nope",
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resp := getSession(t, srv, token, "any")
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
		})
	}
}

func TestGetSession_NotFound(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := sessionAPIFixture(t)
	resp := getSession(t, srv, "dev-eval-token", "missing-session")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestGetSession_KindGate(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()

	realID, err := presences.Create(ctx, "Real", "donor-real-get")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-get")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-real", PresenceID: realID, LivekitRoom: "session-real",
		ListenerID: "l1", Role: "listener",
	}); err != nil {
		t.Fatalf("Create real: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-eval", PresenceID: evalID, LivekitRoom: "session-eval",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create eval: %v", err)
	}

	resp := getSession(t, srv, "dev-eval-token", "sess-real")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("eval token on real: status = %d, want 403", resp.StatusCode)
	}

	resp = getSession(t, srv, "dev-listener-token", "sess-eval")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("listener token on eval: status = %d, want 403", resp.StatusCode)
	}

	resp = getSession(t, srv, "dev-donor-token", "sess-eval")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("donor token on eval: status = %d, want 403", resp.StatusCode)
	}
}

func TestGetSession_EmptyTurnsAndDocument(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()

	evalID, err := presences.CreateEval(ctx, "Eval", "eval-empty-turns")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID:            "sess-empty",
		PresenceID:    evalID,
		LivekitRoom:   "session-sess-empty",
		ListenerID:    "eval-1",
		Role:          "listener",
		TextMode:      true,
		ModelSettings: `{"realtime":{"provider":"ollama"}}`,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	resp := getSession(t, srv, "dev-eval-token", "sess-empty")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc["session_id"] != "sess-empty" {
		t.Fatalf("session_id = %v", doc["session_id"])
	}
	if doc["presence_slug"] != "eval-empty-turns" || doc["kind"] != data.PresenceKindEval {
		t.Fatalf("presence = slug=%v kind=%v", doc["presence_slug"], doc["kind"])
	}
	if doc["role"] != "listener" || doc["text_mode"] != true {
		t.Fatalf("role/text_mode = %v %v", doc["role"], doc["text_mode"])
	}
	if doc["listener_id"] != "eval-1" || doc["livekit_room"] != "session-sess-empty" {
		t.Fatalf("listener/room = %v %v", doc["listener_id"], doc["livekit_room"])
	}
	if doc["ended_at"] != nil {
		t.Fatalf("ended_at = %v, want null", doc["ended_at"])
	}
	turns, ok := doc["turns"].([]any)
	if !ok || len(turns) != 0 {
		t.Fatalf("turns = %#v, want []", doc["turns"])
	}
}

func TestGetSession_TurnsContract(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()

	evalID, err := presences.CreateEval(ctx, "Eval", "eval-turns")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-turns", PresenceID: evalID, LivekitRoom: "session-turns",
		ListenerID: "eval-1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	emptyOutcome := `{"reply":"","cite_paths":[],"abstained":false,"searched":true,"search_queries":["Elias railway"],"read_paths":["wiki/events/railway-career.md"],"tool_calls":[{"name":"wiki_search","args":{"query":"Elias railway"}}],"error":""}`
	if err := sessions.AppendTurn(ctx, "sess-turns", "turn-empty", "Where did Elias work?", emptyOutcome); err != nil {
		t.Fatalf("AppendTurn empty: %v", err)
	}
	failedOutcome := `{"reply":"","cite_paths":[],"abstained":false,"searched":false,"search_queries":[],"read_paths":[],"tool_calls":[],"error":"runner boom"}`
	if err := sessions.AppendTurn(ctx, "sess-turns", "turn-fail", "again?", failedOutcome); err != nil {
		t.Fatalf("AppendTurn fail: %v", err)
	}

	resp := getSession(t, srv, "dev-eval-token", "sess-turns")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	var doc struct {
		Turns []map[string]any `json:"turns"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(doc.Turns) != 2 {
		t.Fatalf("turns len = %d", len(doc.Turns))
	}
	first := doc.Turns[0]
	for _, key := range []string{"turn_id", "user", "reply", "raw_reply", "cite_paths", "abstained", "search_queries", "read_paths", "tool_calls", "events"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("missing field %q in turn: %v", key, first)
		}
	}
	if first["raw_reply"] != "" {
		t.Fatalf("raw_reply = %v, want empty", first["raw_reply"])
	}
	events, ok := first["events"].([]any)
	if !ok {
		t.Fatalf("events = %v, want []", first["events"])
	}
	if events == nil {
		t.Fatal("events is null")
	}
	if first["turn_id"] != "turn-empty" || first["user"] != "Where did Elias work?" {
		t.Fatalf("turn 0 identity = %v", first)
	}
	if first["reply"] != "" {
		t.Fatalf("empty reply = %v", first["reply"])
	}
	if first["searched"] != true {
		t.Fatalf("searched = %v", first["searched"])
	}
	if doc.Turns[1]["turn_id"] != "turn-fail" {
		t.Fatalf("turn 1 id = %v", doc.Turns[1]["turn_id"])
	}
	if doc.Turns[1]["error"] != "runner boom" {
		t.Fatalf("turn 1 error = %v", doc.Turns[1]["error"])
	}
}

func TestGetSession_EventsRoundTrip(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-events")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-events", PresenceID: evalID, LivekitRoom: "session-events",
		ListenerID: "eval-1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	blob := `{"reply":"","raw_reply":"Elias spent summers at the cottage.","cite_paths":[],"abstained":false,"searched":true,"search_queries":["Elias summers"],"read_paths":["wiki/events/summer-cottage.md"],"tool_calls":[{"name":"cite","args":{}}],"events":[{"type":"tool.call","t_ms":10,"name":"cite","call_id":"c2","args":{}},{"type":"llm.text","t_ms":20,"text":"Elias spent summers at the cottage.","accepted":false,"drop_reason":"uncited_assertion"}],"error":""}`
	if err := sessions.AppendTurn(ctx, "sess-events", "turn-1", "Where did Elias spend summers?", blob); err != nil {
		t.Fatalf("AppendTurn: %v", err)
	}

	resp := getSession(t, srv, "dev-eval-token", "sess-events")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	var doc struct {
		Turns []map[string]any `json:"turns"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(doc.Turns) != 1 {
		t.Fatalf("turns len = %d", len(doc.Turns))
	}
	turn := doc.Turns[0]
	if turn["raw_reply"] != "Elias spent summers at the cottage." {
		t.Fatalf("raw_reply = %v", turn["raw_reply"])
	}
	if turn["reply"] != "" {
		t.Fatalf("reply = %v", turn["reply"])
	}
	events, ok := turn["events"].([]any)
	if !ok || len(events) != 2 {
		t.Fatalf("events = %v", turn["events"])
	}
	cite, _ := events[0].(map[string]any)
	args, _ := cite["args"].(map[string]any)
	if cite["type"] != "tool.call" || cite["name"] != "cite" || args == nil {
		t.Fatalf("cite event = %v", cite)
	}
	text, _ := events[1].(map[string]any)
	if text["accepted"] != false || text["drop_reason"] != "uncited_assertion" {
		t.Fatalf("text event = %v", text)
	}
}

func TestPostSession_PersistsHeaderForGet(t *testing.T) {
	t.Parallel()
	srv, _, _, presences := sessionAPIFixture(t)
	ctx := context.Background()
	if _, err := presences.CreateEval(ctx, "Eval", "eval-post-get"); err != nil {
		t.Fatalf("CreateEval: %v", err)
	}

	body := bytes.NewBufferString(`{"presence_slug":"eval-post-get","identity":"eval-case","text_mode":true}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer dev-eval-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST status = %d body = %s", resp.StatusCode, b)
	}
	var created struct {
		SessionID string `json:"session_id"`
		TextMode  bool   `json:"text_mode"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.SessionID == "" || !created.TextMode {
		t.Fatalf("created = %+v", created)
	}

	got := getSession(t, srv, "dev-eval-token", created.SessionID)
	defer got.Body.Close()
	if got.StatusCode != http.StatusOK {
		t.Fatalf("GET status = %d", got.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(got.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc["role"] != "listener" || doc["text_mode"] != true {
		t.Fatalf("header = %v", doc)
	}
	if doc["listener_id"] != "eval-case" || doc["presence_slug"] != "eval-post-get" {
		t.Fatalf("listener/slug = %v %v", doc["listener_id"], doc["presence_slug"])
	}
	turns, _ := doc["turns"].([]any)
	if len(turns) != 0 {
		t.Fatalf("turns = %v", turns)
	}
}
