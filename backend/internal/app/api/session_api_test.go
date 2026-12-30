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
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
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
			AdminToken:    "dev-admin-token",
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

func deployFactorySettings(t *testing.T, repo data.PresenceStore, presenceID string) {
	t.Helper()
	ctx := context.Background()
	doc, err := settingsutil.DefaultDocument(ctx, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("DefaultDocument: %v", err)
	}
	raw, err := settingsutil.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	row, err := repo.InsertPresenceSettings(ctx, presenceID, raw, "test")
	if err != nil {
		t.Fatalf("InsertPresenceSettings: %v", err)
	}
	if err := repo.DeployPresenceSettings(ctx, presenceID, row.ID); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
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

func getSessions(t *testing.T, srv *httptest.Server, token, rawQuery string) *http.Response {
	t.Helper()
	u := srv.URL + "/v1/sessions"
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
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

func getSessionTraces(t *testing.T, srv *httptest.Server, token, id string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/sessions/"+id+"/traces", nil)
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

func postSessionJoin(t *testing.T, srv *httptest.Server, token, id string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/"+id+"/join", nil)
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

func decodeSessionAPIError(t *testing.T, resp *http.Response) sessionAPIError {
	t.Helper()
	var body sessionAPIError
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	return body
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

func TestListSessions_AdminOnly(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := sessionAPIFixture(t)
	tests := map[string]struct {
		token string
		want  int
	}{
		"missing":     {token: "", want: http.StatusUnauthorized},
		"wrong_token": {token: "nope", want: http.StatusUnauthorized},
		"eval_token":  {token: "dev-eval-token", want: http.StatusForbidden},
		"donor_token": {token: "dev-donor-token", want: http.StatusForbidden},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resp := getSessions(t, srv, tc.token, "")
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}

func TestListSessions_AdminReturnsNewestFirst(t *testing.T) {
	t.Parallel()
	srv, db, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()

	realID, err := presences.Create(ctx, "Real", "donor-list-admin")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-list-admin")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-a", PresenceID: realID, LivekitRoom: "r", ListenerID: "l1", Role: "listener",
	}); err != nil {
		t.Fatalf("Create a: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-b", PresenceID: evalID, LivekitRoom: "r", ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create b: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE sessions SET created_at = 1000 WHERE id = ?`, "sess-a"); err != nil {
		t.Fatalf("stamp a: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE sessions SET created_at = 2000 WHERE id = ?`, "sess-b"); err != nil {
		t.Fatalf("stamp b: %v", err)
	}
	if err := sessions.AppendTurn(ctx, "sess-a", "t1", "q", `{"reply":"a","error":""}`); err != nil {
		t.Fatalf("AppendTurn: %v", err)
	}

	resp := getSessions(t, srv, "dev-admin-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	var doc struct {
		Sessions []struct {
			SessionID    string  `json:"session_id"`
			PresenceSlug string  `json:"presence_slug"`
			Kind         string  `json:"kind"`
			Status       string  `json:"status"`
			TurnCount    int     `json:"turn_count"`
			TextMode     bool    `json:"text_mode"`
			EndedAt      *string `json:"ended_at"`
		} `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(doc.Sessions) != 2 {
		t.Fatalf("sessions = %+v", doc.Sessions)
	}
	if doc.Sessions[0].SessionID != "sess-b" || doc.Sessions[1].SessionID != "sess-a" {
		t.Fatalf("order = %+v", doc.Sessions)
	}
	if doc.Sessions[1].TurnCount != 1 || doc.Sessions[0].TurnCount != 0 {
		t.Fatalf("turn_count a=%d b=%d", doc.Sessions[1].TurnCount, doc.Sessions[0].TurnCount)
	}
	if doc.Sessions[1].Kind != data.PresenceKindReal || doc.Sessions[0].Kind != data.PresenceKindEval {
		t.Fatalf("kinds = %+v", doc.Sessions)
	}

	resp = getSessions(t, srv, "dev-admin-token", "kind=real")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("kind filter status = %d", resp.StatusCode)
	}
	doc = struct {
		Sessions []struct {
			SessionID    string  `json:"session_id"`
			PresenceSlug string  `json:"presence_slug"`
			Kind         string  `json:"kind"`
			Status       string  `json:"status"`
			TurnCount    int     `json:"turn_count"`
			TextMode     bool    `json:"text_mode"`
			EndedAt      *string `json:"ended_at"`
		} `json:"sessions"`
	}{}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode kind: %v", err)
	}
	if len(doc.Sessions) != 1 || doc.Sessions[0].SessionID != "sess-a" {
		t.Fatalf("kind=real = %+v", doc.Sessions)
	}
}

func TestListSessions_BadQuery(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := sessionAPIFixture(t)
	tests := map[string]string{
		"limit": "limit=nope",
		"kind":  "kind=other",
	}
	for name, q := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resp := getSessions(t, srv, "dev-admin-token", q)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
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

func TestGetSessionTraces_UnknownAndEmpty(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()

	resp := getSessionTraces(t, srv, "dev-eval-token", "missing-session")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing: status = %d, want 404", resp.StatusCode)
	}

	evalID, err := presences.CreateEval(ctx, "Eval", "eval-traces-empty")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-tr-empty", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	resp = getSessionTraces(t, srv, "dev-eval-token", "sess-tr-empty")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	var doc struct {
		SessionID string `json:"session_id"`
		Traces    []any  `json:"traces"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.SessionID != "sess-tr-empty" || doc.Traces == nil || len(doc.Traces) != 0 {
		t.Fatalf("doc = %+v", doc)
	}
}

func TestGetSessionTraces_ReturnsRowsAndAdminBypassesKind(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()

	realID, err := presences.Create(ctx, "Real", "donor-real-traces")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-traces")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-tr-real", PresenceID: realID, LivekitRoom: "r",
		ListenerID: "l1", Role: "listener",
	}); err != nil {
		t.Fatalf("Create real: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-tr-eval", PresenceID: evalID, LivekitRoom: "e",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create eval: %v", err)
	}
	if err := sessions.PutTrace(ctx, data.SessionTraceRecord{
		SessionID: "sess-tr-eval",
		TurnID:    "t1",
		TraceID:   "trace-eval",
		Spans:     `[{"name":"kodama.turn","span_id":"a1"}]`,
	}); err != nil {
		t.Fatalf("PutTrace: %v", err)
	}

	resp := getSessionTraces(t, srv, "dev-eval-token", "sess-tr-real")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("eval on real traces: %d", resp.StatusCode)
	}

	resp = getSessionTraces(t, srv, "dev-admin-token", "sess-tr-eval")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("admin eval traces: %d %s", resp.StatusCode, body)
	}
	var doc struct {
		SessionID string `json:"session_id"`
		Traces    []struct {
			TurnID  string          `json:"turn_id"`
			TraceID string          `json:"trace_id"`
			Spans   json.RawMessage `json:"spans"`
		} `json:"traces"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.SessionID != "sess-tr-eval" || len(doc.Traces) != 1 {
		t.Fatalf("doc = %+v", doc)
	}
	if doc.Traces[0].TurnID != "t1" || doc.Traces[0].TraceID != "trace-eval" {
		t.Fatalf("trace = %+v", doc.Traces[0])
	}

	resp = getSessionTraces(t, srv, "dev-admin-token", "sess-tr-real")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin real traces: %d", resp.StatusCode)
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
	if doc["ready"] != false {
		t.Fatalf("ready = %v, want false", doc["ready"])
	}
	if doc["ready_at"] != nil {
		t.Fatalf("ready_at = %v, want null", doc["ready_at"])
	}
	if doc["status"] != sessionStatusStarting {
		t.Fatalf("status = %v, want starting", doc["status"])
	}
	if doc["guardrails_version"] != guardrails.Version {
		t.Fatalf("guardrails_version = %v", doc["guardrails_version"])
	}
	gdoc, ok := doc["guardrails"].(map[string]any)
	if !ok {
		t.Fatalf("guardrails = %v", doc["guardrails"])
	}
	if gdoc["persona_yielded"] != false {
		t.Fatalf("persona_yielded = %v", gdoc["persona_yielded"])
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

	emptyOutcome := `{"reply":"","cite_paths":[],"abstained":false,"searched":true,"search_queries":["Elias railway"],"read_paths":["compiled/events/railway-career.md"],"tool_calls":[{"name":"memorome_search","args":{"query":"Elias railway"}}],"error":""}`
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
	for _, key := range []string{"turn_id", "index", "user", "reply", "raw_reply", "cite_paths", "abstained", "search_queries", "read_paths", "tool_calls", "events", "segments", "gate"} {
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
	if first["index"] != float64(1) {
		t.Fatalf("index = %v, want 1", first["index"])
	}
	if segs, _ := first["segments"].([]any); segs == nil {
		t.Fatal("segments is null")
	}
	if doc.Turns[1]["index"] != float64(2) {
		t.Fatalf("turn 1 index = %v", doc.Turns[1]["index"])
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
	blob := `{"reply":"","raw_reply":"Elias spent summers at the cottage.","cite_paths":[],"abstained":false,"searched":true,"search_queries":["Elias summers"],"read_paths":["compiled/events/summer-cottage.md"],"tool_calls":[{"name":"cite","args":{}}],"events":[{"type":"tool.call","t_ms":10,"name":"cite","call_id":"c2","args":{}},{"type":"llm.text","t_ms":20,"text":"Elias spent summers at the cottage.","accepted":false,"drop_reason":"uncited_assertion"}],"error":""}`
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
	id, err := presences.CreateEval(ctx, "Eval", "eval-post-get")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	deployFactorySettings(t, presences, id)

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
		Ready     bool   `json:"ready"`
		Status    string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.SessionID == "" || !created.TextMode {
		t.Fatalf("created = %+v", created)
	}
	if created.Ready || created.Status != sessionStatusStarting {
		t.Fatalf("create ready/status = %+v", created)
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

// The eval token gets a text session unless it asks for audio; text_mode
// alone cannot turn an eval session into a voice one.
func TestPostSession_EvalAudioOptIn(t *testing.T) {
	t.Parallel()
	srv, _, _, presences := sessionAPIFixture(t)
	id, err := presences.CreateEval(context.Background(), "Eval", "eval-audio")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	deployFactorySettings(t, presences, id)

	for _, tc := range []struct {
		body     string
		wantText bool
	}{
		{`{"presence_slug":"eval-audio","text_mode":false}`, true},
		{`{"presence_slug":"eval-audio","audio":true}`, false},
	} {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions", bytes.NewBufferString(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer dev-eval-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var created struct {
			TextMode bool `json:"text_mode"`
		}
		err = json.NewDecoder(resp.Body).Decode(&created)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d err %v", tc.body, resp.StatusCode, err)
		}
		if created.TextMode != tc.wantText {
			t.Fatalf("%s: text_mode = %v, want %v", tc.body, created.TextMode, tc.wantText)
		}
	}
}

func TestPostSessionTurn_NoWorkerUnavailable(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-turn-noworker")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-noworker", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-noworker"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	body := bytes.NewBufferString(`{"user":"hello"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/sess-noworker/turns", body)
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
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	got := decodeSessionAPIError(t, resp)
	if got.Error != "turn_worker_unavailable" || !got.Ready {
		t.Fatalf("error body = %+v", got)
	}
}

func TestPostSessionTurn_ReturnsTurnView(t *testing.T) {
	t.Parallel()
	opts := &natsserver.Options{Port: -1, NoLog: true, NoSigs: true}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5e9) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(func() { nc.Close() })

	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{
		Auth: config.AuthConfig{
			DonorToken: "dev-donor-token", ListenerToken: "dev-listener-token", EvalToken: "dev-eval-token",
		},
		LK: config.LKConfig{URL: "ws://localhost:7880", APIKey: "devkey", APISecret: "devsecret"},
	}
	presenceRepo := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)
	mux := http.NewServeMux()
	registerSessionRoutes(mux, cfg, db, sessions, presenceRepo, nc)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ctx := context.Background()
	evalID, err := presenceRepo.CreateEval(ctx, "Eval", "eval-http-turn")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-http-turn", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-http-turn"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}

	var gotPayload []byte
	_, err = nc.Subscribe(harness.TurnSubject("sess-http-turn"), func(msg *nats.Msg) {
		gotPayload = append([]byte(nil), msg.Data...)
		_ = msg.Respond([]byte(`{"turn_id":"t1","index":1,"user":"Hi","segments":[{"channel":"persona","text":"hello"}],"gate":{"input":"allow","output":"allow"},"cite_paths":[],"search_queries":[],"read_paths":[],"tool_calls":[],"events":[],"error":""}`))
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	body := bytes.NewBufferString(`{"user":"Hi"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/sess-http-turn/turns", body)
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
		t.Fatalf("status = %d body = %s", resp.StatusCode, b)
	}
	var turn map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&turn); err != nil {
		t.Fatal(err)
	}
	if turn["turn_id"] != "t1" || turn["index"] != float64(1) || turn["user"] != "Hi" {
		t.Fatalf("turn = %v", turn)
	}
	if _, ok := turn["turns"]; ok {
		t.Fatal("POST turn must not return a session snapshot")
	}
	var forwarded map[string]any
	if err := json.Unmarshal(gotPayload, &forwarded); err != nil {
		t.Fatalf("forwarded payload: %v %s", err, gotPayload)
	}
	if forwarded["user"] != "Hi" || forwarded["kind"] != "user" {
		t.Fatalf("forwarded = %v", forwarded)
	}
}

func TestPostTurn_ReportsAFailedTurn(t *testing.T) {
	t.Parallel()
	opts := &natsserver.Options{Port: -1, NoLog: true, NoSigs: true}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5e9) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(func() { nc.Close() })

	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{
		Auth: config.AuthConfig{
			DonorToken: "dev-donor-token", ListenerToken: "dev-listener-token", EvalToken: "dev-eval-token",
		},
		LK: config.LKConfig{URL: "ws://localhost:7880", APIKey: "devkey", APISecret: "devsecret"},
	}
	presenceRepo := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)
	mux := http.NewServeMux()
	registerSessionRoutes(mux, cfg, db, sessions, presenceRepo, nc)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ctx := context.Background()
	evalID, err := presenceRepo.CreateEval(ctx, "Eval", "eval-turn-failed")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-turn-failed", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-turn-failed"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}

	_, err = nc.Subscribe(harness.TurnSubject("sess-turn-failed"), func(msg *nats.Msg) {
		_ = msg.Respond([]byte(`{"error":"model unavailable"}`))
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	body := bytes.NewBufferString(`{"user":"Hi"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/sess-turn-failed/turns", body)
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
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(b), "model unavailable") {
		t.Fatalf("status = %d body = %s", resp.StatusCode, b)
	}
}

func TestPostSessionTurn_NotReadyConflict(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-turn-notready")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-notready", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	body := bytes.NewBufferString(`{"user":"hello"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/sess-notready/turns", body)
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
	if resp.StatusCode != http.StatusConflict {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s, want 409", resp.StatusCode, b)
	}
	got := decodeSessionAPIError(t, resp)
	if got.Error != "session_not_ready" || got.Status != sessionStatusStarting || got.Ready {
		t.Fatalf("error body = %+v", got)
	}
}

func TestPostSessionTurn_EndedConflict(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-turn-ended")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-ended", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.Close(ctx, "sess-ended"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	body := bytes.NewBufferString(`{"user":"hello"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/sess-ended/turns", body)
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
	if resp.StatusCode != http.StatusConflict {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s, want 409", resp.StatusCode, b)
	}
	got := decodeSessionAPIError(t, resp)
	if got.Error != "session_ended" || got.Status != sessionStatusEnded {
		t.Fatalf("error body = %+v", got)
	}
}

func TestGetSession_ReadyAfterMarkReady(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-get-ready")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-get-ready", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-get-ready"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	resp := getSession(t, srv, "dev-eval-token", "sess-get-ready")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc["ready"] != true || doc["status"] != sessionStatusReady || doc["ready_at"] == nil {
		t.Fatalf("doc ready fields = %v", doc)
	}
}

func TestPostSessionJoin_AlreadyReady(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-join-ready")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-join-ready", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-join-ready"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	resp := postSessionJoin(t, srv, "dev-eval-token", "sess-join-ready")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, b)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc["status"] != sessionStatusReady || doc["ready"] != true {
		t.Fatalf("join doc = %v", doc)
	}
}

func TestPostSessionJoin_BecomesReady(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-join-wait")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-join-wait", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- sessions.MarkReady(ctx, "sess-join-wait")
	}()

	resp := postSessionJoin(t, srv, "dev-eval-token", "sess-join-wait")
	defer resp.Body.Close()
	if err := <-errCh; err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, b)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc["status"] != sessionStatusReady {
		t.Fatalf("join doc = %v", doc)
	}
}

func TestPostSessionJoin_EndedBeforeReady(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-join-ended")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-join-ended", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.Close(ctx, "sess-join-ended"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	resp := postSessionJoin(t, srv, "dev-eval-token", "sess-join-ended")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s, want 409", resp.StatusCode, b)
	}
	got := decodeSessionAPIError(t, resp)
	if got.Error != "session_ended" || got.Status != sessionStatusEnded {
		t.Fatalf("error body = %+v", got)
	}
}

func TestPostSessionJoin_TimedOut(t *testing.T) {
	t.Parallel()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{
		Auth: config.AuthConfig{
			DonorToken: "dev-donor-token", ListenerToken: "dev-listener-token", EvalToken: "dev-eval-token",
		},
		LK: config.LKConfig{URL: "ws://localhost:7880", APIKey: "devkey", APISecret: "devsecret"},
	}
	presenceRepo := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)
	mux := http.NewServeMux()
	registerSessionRoutesJoinTimeout(mux, cfg, db, sessions, presenceRepo, nil, 40*time.Millisecond)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ctx := context.Background()
	evalID, err := presenceRepo.CreateEval(ctx, "Eval", "eval-join-timeout")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-join-timeout", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	resp := postSessionJoin(t, srv, "dev-eval-token", "sess-join-timeout")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusGatewayTimeout {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s, want 504", resp.StatusCode, b)
	}
	got := decodeSessionAPIError(t, resp)
	if got.Error != "join_timed_out" || got.Status != sessionStatusStarting || got.Ready {
		t.Fatalf("error body = %+v", got)
	}
}

func TestPostSessionJoin_KindGate(t *testing.T) {
	t.Parallel()
	srv, _, sessions, presences := sessionAPIFixture(t)
	ctx := context.Background()
	realID, err := presences.Create(ctx, "Real", "donor-join-gate")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-real-join", PresenceID: realID, LivekitRoom: "r",
		ListenerID: "l1", Role: "listener",
	}); err != nil {
		t.Fatalf("Create real: %v", err)
	}
	resp := postSessionJoin(t, srv, "dev-eval-token", "sess-real-join")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

func TestPostSessionTurn_NoRespondersAfterReady(t *testing.T) {
	t.Parallel()
	opts := &natsserver.Options{Port: -1, NoLog: true, NoSigs: true}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5e9) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(func() { nc.Close() })

	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	cfg := &config.Config{
		Auth: config.AuthConfig{
			DonorToken: "dev-donor-token", ListenerToken: "dev-listener-token", EvalToken: "dev-eval-token",
		},
		LK: config.LKConfig{URL: "ws://localhost:7880", APIKey: "devkey", APISecret: "devsecret"},
	}
	presenceRepo := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)
	mux := http.NewServeMux()
	registerSessionRoutes(mux, cfg, db, sessions, presenceRepo, nc)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ctx := context.Background()
	evalID, err := presenceRepo.CreateEval(ctx, "Eval", "eval-no-responders")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-no-responders", PresenceID: evalID, LivekitRoom: "r",
		ListenerID: "e1", Role: "listener", TextMode: true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-no-responders"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}

	started := time.Now()
	body := bytes.NewBufferString(`{"user":"Hi"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/sessions/sess-no-responders/turns", body)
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
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("no-responders took %s, want a single NATS request", elapsed)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s, want 503", resp.StatusCode, b)
	}
	got := decodeSessionAPIError(t, resp)
	if got.Error != "turn_worker_unavailable" || !got.Ready {
		t.Fatalf("error body = %+v", got)
	}
}
