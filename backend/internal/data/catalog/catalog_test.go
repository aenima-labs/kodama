package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/google/uuid"
)

// TestURL returns the Postgres DSN for integration tests or skips.
// Local: uv run inv dev.up (Compose publishes 5432) then
//
//	KODAMA_TEST_POSTGRES_URL=postgres://kodama:kodama@localhost:5432/kodama?sslmode=disable go test ./internal/data/catalog/
func testURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	return url
}

func openStore(t *testing.T) *catalog.Store {
	t.Helper()
	ctx := context.Background()
	s, err := catalog.Open(ctx, testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestPresenceLifecycle(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	slug := "test-" + uuid.NewString()[:8]

	p := catalog.Presence{ID: uuid.NewString(), Slug: slug, DisplayName: "Test", Notes: "kit"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })

	dup := catalog.Presence{ID: uuid.NewString(), Slug: slug, DisplayName: "Dup"}
	if err := s.InsertPresence(ctx, dup); !catalog.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation, got %v", err)
	}

	got, err := s.GetPresenceBySlug(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != catalog.StatusProvisioning || got.Kind != catalog.KindReal || got.Notes != "kit" {
		t.Fatalf("unexpected row %+v", got)
	}

	if err := s.SetPresenceStatus(ctx, p.ID, "bogus"); err == nil {
		t.Fatal("expected invalid status error")
	}
	if err := s.SetPresenceStatus(ctx, p.ID, catalog.StatusActive); err != nil {
		t.Fatal(err)
	}
	doc := `{"models":{"stt":{"provider":"local","model":"base.en"},"realtime":{"provider":"ollama-local","model":"gemma4:e4b"},"tts":{"provider":"openai"},"memorizer":{"provider":"ollama-local","model":"gemma4:e4b"},"vad":{"end_silence_frames":45,"speech_threshold":500}},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`
	row, err := s.InsertPresenceSettings(ctx, p.ID, doc, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeployPresenceSettings(ctx, p.ID, row.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetPresence(ctx, p.ID)
	if got.Status != catalog.StatusActive || got.ActiveSettingsID != row.ID {
		t.Fatalf("update not applied: %+v", got)
	}

	list, err := s.ListPresences(ctx, catalog.KindReal)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range list {
		if row.ID == p.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("presence missing from list")
	}

	if err := s.DeletePresence(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPresence(ctx, p.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestInviteConsumeMintsScopedToken(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "inv-" + uuid.NewString()[:8], DisplayName: "Inv"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })

	if _, err := s.CreateInvite(ctx, p.ID, "admin", "op@kodama.house", time.Hour); err == nil {
		t.Fatal("expected role validation error")
	}
	inv, err := s.CreateInvite(ctx, p.ID, "donor", "op@kodama.house", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Code) != 16 {
		t.Fatalf("code %q should be 16 hex chars", inv.Code)
	}

	raw, role, presenceID, err := s.ConsumeInvite(ctx, inv.Code)
	if err != nil {
		t.Fatal(err)
	}
	if role != "donor" || presenceID != p.ID || raw == "" {
		t.Fatalf("unexpected consume result role=%s presence=%s", role, presenceID)
	}
	if _, _, _, err := s.ConsumeInvite(ctx, inv.Code); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("second consume should fail with not found, got %v", err)
	}

	tok, err := s.LookupDeviceToken(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if tok.Role != "donor" || tok.PresenceID != p.ID {
		t.Fatalf("token not scoped: %+v", tok)
	}
	if _, err := s.LookupDeviceToken(ctx, "nope"); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}

	got, _ := s.GetPresence(ctx, p.ID)
	if got.Status != catalog.StatusActive {
		t.Fatalf("donor invite should activate presence, status=%s", got.Status)
	}

	invites, err := s.ListInvites(ctx, p.ID)
	if err != nil || len(invites) != 1 || invites[0].Status != catalog.InviteConsumed {
		t.Fatalf("list invites: %v %+v", err, invites)
	}
}

func TestNFCKeys(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "nfc-" + uuid.NewString()[:8], DisplayName: "NFC"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })

	uid := "04:" + uuid.NewString()[:11]
	pub := uuid.NewString()[:12]
	k, err := s.InsertNFCKey(ctx, uid, pub, p.ID, "kitchen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertNFCKey(ctx, uid, "other", p.ID, ""); !catalog.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on uid, got %v", err)
	}
	byUID, err := s.GetNFCKeyByUID(ctx, uid)
	if err != nil || byUID.ID != k.ID {
		t.Fatalf("get by uid: %v", err)
	}
	byPub, err := s.GetNFCKeyByPublicID(ctx, pub)
	if err != nil || byPub.PresenceID != p.ID {
		t.Fatalf("get by public id: %v", err)
	}
	if err := s.RelabelNFCKey(ctx, k.ID, "hall"); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchNFCKey(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeNFCKey(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeNFCKey(ctx, k.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("second revoke should be not found, got %v", err)
	}
	keys, _ := s.ListNFCKeys(ctx, p.ID)
	if len(keys) != 1 || keys[0].Label != "hall" || keys[0].RevokedAt == nil || keys[0].LastSeenAt == nil {
		t.Fatalf("unexpected keys %+v", keys)
	}
}

func TestEvalRunsAndOperators(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "eval-" + uuid.NewString()[:8], DisplayName: "Eval"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })

	op, err := s.UpsertOperator(ctx, "Anton@Kodama.House", "Anton", "")
	if err != nil {
		t.Fatal(err)
	}
	if op.Email != "anton@kodama.house" || op.Role != "admin" {
		t.Fatalf("operator %+v", op)
	}
	again, _ := s.UpsertOperator(ctx, "anton@kodama.house", "", "pic")
	if again.ID != op.ID || again.Name != "Anton" || again.Picture != "pic" {
		t.Fatalf("upsert should keep id and merge fields: %+v", again)
	}

	settingsID := uuid.NewString()
	run, err := s.CreateEvalRun(ctx, p.ID, "grounding", []string{"must_not_search_when_chitchat/chitchat-001"}, "smoke", op.Email, settingsID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != catalog.RunQueued || len(run.CaseIDs) != 1 || run.SettingsID != settingsID {
		t.Fatalf("run %+v", run)
	}
	if err := s.MarkEvalRunStarted(ctx, run.ID, "exec-1"); err != nil {
		t.Fatal(err)
	}
	cases := []catalog.EvalRunCase{
		{CaseID: "must_not_search_when_chitchat/chitchat-001", Passed: true, ElapsedSec: 1.5, SessionID: "sess-link", Transcript: json.RawMessage(`{"turns":[]}`), Grades: json.RawMessage(`[{"grader":"chitchat","passed":true}]`)},
		{CaseID: "must_cite_when_grounded/elias-work-001", Passed: false, FailedChecks: []string{"cite_paths"}, Grades: json.RawMessage(`{"grades":[]}`)},
	}
	if err := s.FinishEvalRun(ctx, run.ID, "0.3.0", cases); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetEvalRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != catalog.RunFailed || got.NPass != 1 || got.NCases != 2 || got.PackVersion != "0.3.0" || got.FinishedAt == nil || got.SettingsID != settingsID {
		t.Fatalf("finished run %+v", got)
	}
	list, _ := s.ListEvalRuns(ctx, p.ID, 10)
	if len(list) != 1 {
		t.Fatalf("expected one run, got %d", len(list))
	}
	rows, err := s.ListEvalRunCases(ctx, run.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("cases: %v %d", err, len(rows))
	}
	c, err := s.GetEvalRunCase(ctx, run.ID, "must_not_search_when_chitchat/chitchat-001")
	if err != nil || string(c.Transcript) != `{"turns": []}` && string(c.Transcript) != `{"turns":[]}` {
		t.Fatalf("case transcript: %v %s", err, c.Transcript)
	}
	if c.SessionID != "sess-link" {
		t.Fatalf("session_id = %q", c.SessionID)
	}
	links, err := s.ListEvalCasesBySession(ctx, []string{"sess-link", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].RunID != run.ID || links[0].PresenceID != p.ID || links[0].PackID != "grounding" || links[0].CaseID != c.CaseID || !links[0].Passed || links[0].SessionID != "sess-link" {
		t.Fatalf("links %+v", links)
	}
	if !strings.Contains(string(links[0].Grades), `"chitchat"`) {
		t.Fatalf("grades = %s", links[0].Grades)
	}
	none, err := s.ListEvalCasesBySession(ctx, nil)
	if err != nil || len(none) != 0 {
		t.Fatalf("empty lookup: %v %d", err, len(none))
	}

	other, _ := s.CreateEvalRun(ctx, p.ID, "grounding", nil, "", op.Email, "")
	if err := s.MarkEvalRunError(ctx, other.ID, "job failed", "Traceback: hidden"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetEvalRun(ctx, other.ID)
	if got.Status != catalog.RunError || got.Error != "job failed" || got.ErrorStack != "" || got.SettingsID != "" {
		t.Fatalf("error run %+v", got)
	}

	live, err := s.CreateEvalRun(ctx, p.ID, "grounding", nil, "", op.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkEvalRunStarted(ctx, live.ID, "local:"+live.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvalRunCase(ctx, live.ID, "0.3.0", 2, catalog.EvalRunCase{
		CaseID: "c1", Passed: true, ElapsedSec: 1.2, SessionID: "sess-live", Transcript: json.RawMessage(`{"turns":[]}`),
	}); err != nil {
		t.Fatal(err)
	}
	liveLinks, err := s.ListEvalCasesBySession(ctx, []string{"sess-live"})
	if err != nil || len(liveLinks) != 1 || liveLinks[0].CaseID != "c1" || liveLinks[0].RunID != live.ID {
		t.Fatalf("append link: %v %+v", err, liveLinks)
	}
	progress, err := s.GetEvalRun(ctx, live.ID)
	if err != nil {
		t.Fatal(err)
	}
	if progress.Status != catalog.RunRunning || progress.NPass != 1 || progress.NCases != 2 || progress.PackVersion != "0.3.0" {
		t.Fatalf("progress run %+v", progress)
	}
	if err := s.MarkEvalRunCanceled(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvalRunCase(ctx, live.ID, "0.3.0", 2, catalog.EvalRunCase{CaseID: "c2", Passed: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishEvalRun(ctx, live.ID, "0.3.0", []catalog.EvalRunCase{{CaseID: "late", Passed: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkEvalRunError(ctx, live.ID, "too late", "ignored"); err != nil {
		t.Fatal(err)
	}
	canceled, err := s.GetEvalRun(ctx, live.ID)
	if err != nil {
		t.Fatal(err)
	}
	if canceled.Status != catalog.RunCanceled || canceled.NPass != 1 || canceled.Error != "" {
		t.Fatalf("canceled run %+v", canceled)
	}
	if err := s.MarkEvalRunCanceled(ctx, live.ID); !errors.Is(err, catalog.ErrConflict) {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestPromptVersions(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()

	listed, err := s.ListPrompts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, row := range listed {
		found[row.Name] = true
		if len(row.Versions) == 0 {
			t.Fatalf("no versions for %s", row.Name)
		}
	}
	for _, name := range []string{"friend", "interviewer", "schema_default", "recall_reader"} {
		if !found[name] {
			t.Fatalf("factory seed missing %s", name)
		}
	}

	latest, err := s.LatestPrompt(ctx, "friend")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.InsertPrompt(ctx, "friend", latest.Body, "test")
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != latest.Version {
		t.Fatalf("unchanged body should not bump version: got %d want %d", again.Version, latest.Version)
	}

	token := uuid.NewString()
	body := latest.Body + "\n\n<!-- " + token + " -->\n"
	created, err := s.InsertPrompt(ctx, "friend", body, "tester@kodama.house")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.DB().ExecContext(ctx, `DELETE FROM prompt_versions WHERE name = $1 AND version = $2`, "friend", created.Version)
	})
	if created.Version != latest.Version+1 {
		t.Fatalf("expected version %d, got %d", latest.Version+1, created.Version)
	}
	got, err := s.GetPrompt(ctx, "friend", created.Version)
	if err != nil || got.Body != strings.TrimSpace(body) {
		t.Fatalf("get created: %v body match %v", err, got.Body == strings.TrimSpace(body))
	}

	if _, err := s.InsertPrompt(ctx, "not-a-template", "x", "test"); err == nil {
		t.Fatal("expected unknown name")
	}

	if err := s.PromptVersionsExist(ctx, map[string]int{"friend": created.Version}); err != nil {
		t.Fatal(err)
	}
	if err := s.PromptVersionsExist(ctx, map[string]int{"friend": 9999}); err == nil {
		t.Fatal("expected missing version")
	}
}

func TestFactoryPromptRecordsChangedBody(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	rows, err := s.DB().QueryContext(ctx, `SELECT version, body FROM prompt_versions WHERE name = 'interviewer' ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	type saved struct {
		version int
		body    string
	}
	var before []saved
	for rows.Next() {
		var row saved
		if err := rows.Scan(&row.version, &row.body); err != nil {
			t.Fatal(err)
		}
		before = append(before, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if len(before) == 0 {
		t.Fatal("expected a seeded interviewer prompt")
	}
	maxBefore := before[len(before)-1].version
	if _, err := s.DB().ExecContext(ctx, `UPDATE prompt_versions SET body = 'stale interviewer' WHERE name = 'interviewer'`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	reopened, err := catalog.Open(ctx, testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = reopened.DB().ExecContext(ctx, `DELETE FROM prompt_versions WHERE name = 'interviewer' AND version > $1`, maxBefore)
		for _, row := range before {
			_, _ = reopened.DB().ExecContext(ctx, `UPDATE prompt_versions SET body = $1 WHERE name = 'interviewer' AND version = $2`, row.body, row.version)
		}
		reopened.Close()
	})
	latest, err := reopened.LatestPrompt(ctx, "interviewer")
	if err != nil {
		t.Fatal(err)
	}
	if latest.Version != maxBefore+1 {
		t.Fatalf("version = %d, want %d", latest.Version, maxBefore+1)
	}
	if !strings.Contains(latest.Body, "Auto, Hold, or Tap") {
		t.Fatalf("new factory body missing listen-mode line: %s", latest.Body)
	}
	again, err := catalog.Open(ctx, testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { again.Close() })
	stuck, err := again.LatestPrompt(ctx, "interviewer")
	if err != nil {
		t.Fatal(err)
	}
	if stuck.Version != latest.Version {
		t.Fatalf("second open version = %d, want %d", stuck.Version, latest.Version)
	}
}

func TestPresenceSettingsLifecycle(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "set-" + uuid.NewString()[:8], DisplayName: "Settings"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })

	doc := `{"models":{"stt":{"provider":"local","model":"base.en"},"realtime":{"provider":"ollama-local","model":"gemma4:e4b"},"tts":{"provider":"local","voice":"en_US-lessac-medium"},"memorizer":{"provider":"ollama-local","model":"gemma4:e4b"},"vad":{"end_silence_frames":45,"speech_threshold":500}},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`
	draft, err := s.InsertPresenceSettings(ctx, p.ID, doc, "op")
	if err != nil {
		t.Fatal(err)
	}
	if draft.Active || draft.FrozenAt != nil {
		t.Fatalf("new row should be inactive draft: %+v", draft)
	}
	if err := s.UpdatePresenceSettingsDocument(ctx, draft.ID, doc); err != nil {
		t.Fatal(err)
	}
	if err := s.DeployPresenceSettings(ctx, p.ID, draft.ID); err != nil {
		t.Fatal(err)
	}
	active, err := s.GetActiveSettings(ctx, p.ID)
	if err != nil || !active.Active || active.FrozenAt == nil {
		t.Fatalf("active: %v %+v", err, active)
	}
	if err := s.UpdatePresenceSettingsDocument(ctx, draft.ID, doc); !errors.Is(err, catalog.ErrFrozen) {
		t.Fatalf("update frozen: %v", err)
	}
	if err := s.DeletePresenceSettings(ctx, draft.ID); !errors.Is(err, catalog.ErrActive) {
		t.Fatalf("delete active: %v", err)
	}
	clone, err := s.InsertPresenceSettings(ctx, p.ID, doc, "op")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePresenceSettings(ctx, clone.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.FreezePresenceSettings(ctx, active.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMarkEvalRunErrorStoresStackWhenFlagOn(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	shutdown, err := telemetry.Install(ctx, telemetry.Config{
		Enabled:  true,
		Exporter: "none",
		Instruments: map[string]any{
			"default":   true,
			"exception": map[string]any{"stack": true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shutdown(context.Background()) })

	p := catalog.Presence{ID: uuid.NewString(), Slug: "stack-" + uuid.NewString()[:8], DisplayName: "Stack"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })
	op, err := s.UpsertOperator(ctx, "stack@kodama.house", "Stack", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateEvalRun(ctx, p.ID, "grounding", nil, "", op.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	const stack = "Traceback (most recent call last):\nRuntimeError: boom\n"
	if err := s.MarkEvalRunError(ctx, run.ID, "RuntimeError: boom", stack); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetEvalRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Error != "RuntimeError: boom" || got.ErrorStack != stack {
		t.Fatalf("error = %q stack = %q", got.Error, got.ErrorStack)
	}
}
