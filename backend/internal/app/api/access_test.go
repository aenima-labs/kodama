//go:build sqlite_fts5

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
)

type accessFixture struct {
	mux      *http.ServeMux
	db       *data.DB
	catalog  *memCatalog
	sessions map[string]string
}

// newAccessFixture serves the presence routes over two presences, home and
// away, with one sign-in of each kind on home. It binds requestAuth, so its
// tests must not run in parallel.
func newAccessFixture(t *testing.T) accessFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	root := filepath.Join(dir, "memoromes")
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	presences := data.NewPresenceRepo(db)
	ids := map[string]string{}
	for _, slug := range []string{"home", "away"} {
		id, err := presences.Create(ctx, slug, slug)
		if err != nil {
			t.Fatal(err)
		}
		ids[slug] = id
		deployFactorySettings(t, presences, id)
		for _, rel := range []string{"raw/transcripts/session-anna.md", "raw/media/photos/mill.jpg"} {
			path := filepath.Join(root, slug, rel)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("what Anna said"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	anna, boris := uuid.NewString(), uuid.NewString()
	f := accessFixture{mux: http.NewServeMux(), db: db, sessions: map[string]string{}}
	f.catalog = &memCatalog{
		listeners: map[string]catalog.Listener{
			anna:  {ID: anna, PresenceID: ids["home"], DisplayName: "Anna"},
			boris: {ID: boris, PresenceID: ids["home"], DisplayName: "Boris"},
		},
		tokens: map[string]catalog.DeviceToken{
			"donor-home":     {ID: "1", Role: "donor", PresenceID: ids["home"]},
			"admin-donor":    {ID: "2", Role: "donor", PresenceID: ids["home"], Admin: true},
			"unnamed-home":   {ID: "3", Role: "listener", PresenceID: ids["home"]},
			"anna-home":      {ID: "4", Role: "listener", PresenceID: ids["home"], ListenerID: anna},
			"boris-home":     {ID: "5", Role: "listener", PresenceID: ids["home"], ListenerID: boris},
			"admin-listener": {ID: "6", Role: "listener", PresenceID: ids["home"], ListenerID: boris, Admin: true},
		},
	}
	cfg := &config.Config{Auth: config.AuthConfig{
		DonorToken: "static-donor", ListenerToken: "static-listener", EvalToken: "static-eval", AdminToken: "static-admin",
	}, LK: config.LKConfig{URL: "ws://localhost:7880", APIKey: "devkey", APISecret: "devsecret"}}
	prev := requestAuth
	bindRequestAuth(cfg, db, nil)
	requestAuth.cat = f.catalog
	t.Cleanup(func() { requestAuth = prev })

	repo := data.NewSessionRepo(db)
	for name, s := range map[string]struct{ slug, role, listener string }{
		"anna's session":  {"home", "listener", anna},
		"donor's session": {"home", "donor", "phone"},
		"away's session":  {"away", "listener", "phone"},
	} {
		id := uuid.NewString()
		if err := repo.Create(ctx, data.SessionCreate{
			ID: id, PresenceID: ids[s.slug], LivekitRoom: "session-" + id, ListenerID: s.listener, Role: s.role, ModelSettings: "{}",
		}); err != nil {
			t.Fatal(err)
		}
		f.sessions[name] = id
	}

	registerPresenceRoutes(f.mux, cfg, presences, nil, nil)
	registerMemoromeRoutes(f.mux, cfg, db, presences, data.NewFilesystemMediaStore(db, root), data.NewFilesystemMediaStagingStore(db, root), nil)
	registerPhotoRoutes(f.mux, cfg, db, presences, root)
	registerTranscriptRoutes(f.mux, cfg, presences, data.NewConversationRepo(db))
	registerOnboardingRoutes(f.mux, cfg, presences, nil, root)
	registerSessionRoutes(f.mux, cfg, db, repo, presences, nil)
	registerHandoffRoutes(f.mux, cfg, db)
	return f
}

func (f accessFixture) do(method, path, token, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

const (
	ok           = http.StatusOK
	unauthorized = http.StatusUnauthorized
	forbidden    = http.StatusForbidden
)

func TestAccess_DonorRoutes(t *testing.T) {
	f := newAccessFixture(t)
	for _, tc := range []struct {
		token      string
		home, away int
		// platform routes also take the admin token.
		platformHome, platformAway int
	}{
		{"", unauthorized, unauthorized, unauthorized, unauthorized},
		{"wrong", unauthorized, unauthorized, unauthorized, unauthorized},
		{"static-donor", ok, ok, ok, ok},
		{"static-listener", unauthorized, unauthorized, unauthorized, unauthorized},
		{"static-eval", unauthorized, unauthorized, unauthorized, unauthorized},
		{"static-admin", unauthorized, unauthorized, ok, ok},
		{"donor-home", ok, forbidden, ok, forbidden},
		{"admin-donor", ok, ok, ok, ok},
		{"unnamed-home", unauthorized, unauthorized, unauthorized, unauthorized},
		{"anna-home", unauthorized, unauthorized, unauthorized, unauthorized},
		{"admin-listener", unauthorized, unauthorized, unauthorized, unauthorized},
	} {
		check := func(path string, want int) {
			t.Helper()
			if got, body := f.do(http.MethodGet, path, tc.token, ""); got != want {
				t.Errorf("%q GET %s: %d %q, want %d", tc.token, path, got, strings.TrimSpace(body), want)
			}
		}
		check("/v1/presences/home/transcript", tc.home)
		check("/v1/presences/away/transcript", tc.away)
		for _, path := range []string{
			"/v1/memoromes/%s/tree", "/v1/wikis/%s/tree", "/v1/memoromes/%s/media",
			"/v1/memoromes/%s/file?path=raw/transcripts/session-anna.md",
			"/v1/presences/%s/settings",
		} {
			check(strings.Replace(path, "%s", "home", 1), tc.platformHome)
			check(strings.Replace(path, "%s", "away", 1), tc.platformAway)
		}
	}
}

// Every route that changes a presence refuses a donor signed in to another one.
func TestAccess_DonorCannotChangeAnotherPresence(t *testing.T) {
	f := newAccessFixture(t)
	for _, route := range []string{
		"DELETE /v1/presences/away",
		"PUT /v1/presences/away/settings",
		"POST /v1/presences/away/settings/some-id/deploy",
		"POST /v1/memoromes/away/media",
		"POST /v1/memoromes/away/media/staging",
		"PATCH /v1/memoromes/away/media/staging/b",
		"POST /v1/memoromes/away/media/staging/b/files",
		"DELETE /v1/memoromes/away/media/staging/b/items/i",
		"POST /v1/memoromes/away/media/staging/b/commit",
		"DELETE /v1/memoromes/away/media/staging/b",
		"GET /v1/presences/away/onboarding",
		"GET /v1/presences/away/onboarding/form",
		"GET /v1/presences/away/onboarding/ask",
		"GET /v1/presences/away/onboarding/persona-spec",
		"POST /v1/presences/away/onboarding/answer",
		"POST /v1/presences/away/onboarding/skip",
		"POST /v1/presences/away/onboarding/facts",
	} {
		method, path, _ := strings.Cut(route, " ")
		if got, body := f.do(method, path, "donor-home", "{}"); got != forbidden {
			t.Errorf("%s: %d %q, want 403", route, got, strings.TrimSpace(body))
		}
	}
	if got, _ := f.do(http.MethodPost, "/v1/presences", "donor-home", `{"slug":"new","display_name":"New"}`); got != forbidden {
		t.Errorf("create presence: %d, want 403", got)
	}
	if got, _ := f.do(http.MethodPost, "/v1/presences", "static-donor", `{"slug":"new","display_name":"New"}`); got != http.StatusCreated {
		t.Errorf("create presence with the deployment token: %d, want 201", got)
	}
}

func TestAccess_PresenceList(t *testing.T) {
	f := newAccessFixture(t)
	for token, want := range map[string]string{
		"": "401", "wrong": "401",
		"static-donor": "home,away", "static-listener": "home,away", "static-admin": "home,away",
		"admin-listener": "home,away", "donor-home": "home", "unnamed-home": "home", "anna-home": "home",
	} {
		code, body := f.do(http.MethodGet, "/v1/presences", token, "")
		got := "401"
		if code == ok {
			var list []data.Presence
			if err := json.Unmarshal([]byte(body), &list); err != nil {
				t.Fatal(err)
			}
			got = ""
			for _, slug := range []string{"home", "away"} {
				for _, p := range list {
					if p.Slug == slug {
						got = strings.TrimPrefix(got+","+slug, ",")
					}
				}
			}
		}
		if got != want {
			t.Errorf("%q: %s (%d), want %s", token, got, code, want)
		}
	}
}

func TestAccess_PhotosAndNewSessions(t *testing.T) {
	f := newAccessFixture(t)
	for token, away := range map[string]int{
		"static-listener": ok, "admin-listener": ok, "donor-home": forbidden, "unnamed-home": forbidden, "anna-home": forbidden,
	} {
		for slug, want := range map[string]int{"home": ok, "away": away} {
			if got, _ := f.do(http.MethodGet, "/v1/presences/"+slug+"/photos/mill.jpg", token, ""); got != want {
				t.Errorf("%s photo of %s: %d, want %d", token, slug, got, want)
			}
			if got, body := f.do(http.MethodPost, "/v1/sessions", token, `{"presence_slug":"`+slug+`"}`); got != want {
				t.Errorf("%s session on %s: %d %q, want %d", token, slug, got, strings.TrimSpace(body), want)
			}
		}
	}
}

func TestAccess_StoredSessions(t *testing.T) {
	f := newAccessFixture(t)
	for _, tc := range []struct {
		token               string
		annas, donors, away int
	}{
		{"static-listener", ok, ok, ok},
		{"static-admin", ok, ok, ok},
		{"admin-listener", ok, ok, ok},
		{"anna-home", ok, forbidden, forbidden},
		{"boris-home", forbidden, forbidden, forbidden},
		{"unnamed-home", ok, forbidden, forbidden},
		{"donor-home", forbidden, ok, forbidden},
		{"wrong", unauthorized, unauthorized, unauthorized},
	} {
		for name, want := range map[string]int{"anna's session": tc.annas, "donor's session": tc.donors, "away's session": tc.away} {
			for _, suffix := range []string{"", "/traces"} {
				if got, _ := f.do(http.MethodGet, "/v1/sessions/"+f.sessions[name]+suffix, tc.token, ""); got != want {
					t.Errorf("%s reads %s%s: %d, want %d", tc.token, name, suffix, got, want)
				}
			}
		}
	}
	if got, _ := f.do(http.MethodPost, "/v1/sessions/"+f.sessions["anna's session"]+"/join", "boris-home", ""); got != forbidden {
		t.Errorf("boris joins anna's session: %d, want 403", got)
	}
}

// A browser paired by QR opens what the phone that approved it opens.
func TestAccess_HandoffKeepsTheApproversScope(t *testing.T) {
	f := newAccessFixture(t)
	pair := func(approver, role string) string {
		t.Helper()
		_, body := f.do(http.MethodPost, "/v1/handoff", "", `{"role":"`+role+`"}`)
		var start struct{ ID, Code string }
		if err := json.Unmarshal([]byte(body), &start); err != nil {
			t.Fatal(err)
		}
		if code, body := f.do(http.MethodPost, "/v1/handoff/"+start.Code+"/complete", approver, ""); code != http.StatusNoContent {
			t.Fatalf("%s approves: %d %s", approver, code, body)
		}
		_, body = f.do(http.MethodGet, "/v1/handoff/"+start.ID, "", "")
		var done struct{ Token string }
		if err := json.Unmarshal([]byte(body), &done); err != nil || done.Token == "" {
			t.Fatalf("no token: %s %v", body, err)
		}
		return done.Token
	}

	donor := pair("donor-home", "donor")
	if got, _ := f.do(http.MethodGet, "/v1/presences/home/transcript", donor, ""); got != ok {
		t.Errorf("paired donor on home: %d", got)
	}
	if got, _ := f.do(http.MethodGet, "/v1/presences/away/transcript", donor, ""); got != forbidden {
		t.Errorf("paired donor on away: %d, want 403", got)
	}
	listener := pair("boris-home", "listener")
	if got, _ := f.do(http.MethodGet, "/v1/sessions/"+f.sessions["anna's session"], listener, ""); got != forbidden {
		t.Errorf("browser paired by boris reads anna's session: %d, want 403", got)
	}
	static := pair("static-donor", "donor")
	if got, _ := f.do(http.MethodGet, "/v1/presences/away/transcript", static, ""); got != ok {
		t.Errorf("browser paired by the deployment token: %d, want 200", got)
	}

	// A token stored before its approver was recorded no longer works.
	if _, err := f.db.Exec(context.Background(), `UPDATE device_tokens SET approved_by = ''`); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.do(http.MethodGet, "/v1/presences/away/transcript", static, ""); got != unauthorized {
		t.Errorf("token without an approver: %d, want 401", got)
	}
}

// A catalog that cannot answer never widens what a token opens.
func TestAccess_CatalogFailureRefuses(t *testing.T) {
	f := newAccessFixture(t)
	f.catalog.down = true
	for _, path := range []string{"/v1/presences", "/v1/presences/away/transcript", "/v1/sessions/" + f.sessions["away's session"]} {
		if got, body := f.do(http.MethodGet, path, "donor-home", ""); got == ok {
			t.Errorf("%s: 200 %q", path, body)
		}
	}
}

func TestDeletePresenceWithSessionsIsAConflict(t *testing.T) {
	f := newAccessFixture(t)
	if got, body := f.do(http.MethodDelete, "/v1/presences/home", "donor-home", ""); got != http.StatusConflict || strings.Contains(body, "FOREIGN") {
		t.Errorf("delete: %d %q, want 409 without the database error", got, body)
	}
}
