package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

func TestCLITokenHMAC(t *testing.T) {
	m, err := newSessionManager("secret", false)
	if err != nil {
		t.Fatal(err)
	}
	tok, exp := m.issueCLIToken("op-1", time.Now())
	if m.cliOperatorID(tok, time.Now()) != "op-1" {
		t.Fatalf("cliOperatorID = %q", m.cliOperatorID(tok, time.Now()))
	}
	if !exp.After(time.Now().Add(23 * time.Hour)) {
		t.Fatalf("expiry %s is not about a day out", exp)
	}
	// Change the signature's last character; "A" when it already ends in "A"
	// would be the same token, so pick another.
	last := "A"
	if strings.HasSuffix(tok, "A") {
		last = "B"
	}
	forged := tok[:len(tok)-1] + last
	if m.cliOperatorID(forged, time.Now()) != "" {
		t.Fatal("forged bearer accepted")
	}
	expired, _ := m.issueCLIToken("op-1", time.Now().Add(-48*time.Hour))
	if m.cliOperatorID(expired, time.Now()) != "" {
		t.Fatal("expired bearer accepted")
	}
	rec := httptest.NewRecorder()
	m.issue(rec, "op-1")
	if m.cliOperatorID(rec.Result().Cookies()[0].Value, time.Now()) != "" {
		t.Fatal("session cookie accepted as a cli bearer")
	}

	state := "abcdefghijklmnopqrst"
	code := m.issueCLICode("op-1", state, time.Now())
	if m.cliCodeOperatorID(code, state, time.Now()) != "op-1" {
		t.Fatal("code did not round-trip")
	}
	if m.cliCodeOperatorID(code, "zzzzzzzzzzzzzzzz", time.Now()) != "" {
		t.Fatal("code accepted for a different state")
	}
	if m.cliCodeOperatorID(code, state, time.Now().Add(2*time.Minute)) != "" {
		t.Fatal("expired code accepted")
	}
}

func TestLoopbackRedirect(t *testing.T) {
	ok := []string{
		"http://127.0.0.1:9/callback",
		"http://localhost:3456/callback",
	}
	for _, raw := range ok {
		if err := loopbackRedirect(raw); err != nil {
			t.Errorf("loopbackRedirect(%q) = %v", raw, err)
		}
	}
	bad := []string{
		"https://127.0.0.1:9/callback",
		"http://evil.example/callback",
		"http://127.0.0.1/callback",
		"http://127.0.0.1:9/callback/extra",
		"http://127.0.0.1:9/callback?x=1",
		"http://user@127.0.0.1:9/callback",
		"http://127.0.0.1:9/callback#x",
		"http://127.0.0.1.evil:9/callback",
		"http://127.0.0.1:9/other",
	}
	for _, raw := range bad {
		if err := loopbackRedirect(raw); err == nil {
			t.Errorf("loopbackRedirect(%q) accepted", raw)
		}
	}
}

func TestCLIStartRejectsOpenRedirect(t *testing.T) {
	_, srv := newOAuthServer(t, nil)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	bad, err := client.Get(srv.URL + "/auth/cli/start?redirect_uri=" + url.QueryEscape("https://evil.example/callback") + "&state=abcdefghijklmnopqrst")
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("open redirect status %d", bad.StatusCode)
	}
	good, err := client.Get(srv.URL + "/auth/cli/start?redirect_uri=" + url.QueryEscape("http://127.0.0.1:9/callback") + "&state=abcdefghijklmnopqrst")
	if err != nil {
		t.Fatal(err)
	}
	good.Body.Close()
	if good.StatusCode != http.StatusFound {
		t.Fatalf("start status %d", good.StatusCode)
	}
	loc := good.Header.Get("Location")
	if !strings.Contains(loc, "accounts.google.com") {
		t.Fatalf("start location %q", loc)
	}
	if strings.Contains(loc, "127.0.0.1") {
		t.Fatalf("start sent the browser to the loopback: %s", loc)
	}
}

func TestCLIBearerIsOperator(t *testing.T) {
	pg := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if pg == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	cat, err := catalog.Open(context.Background(), pg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cat.Close() })

	googleToken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"ya","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(googleToken.Close)

	s, srv := newOAuthServer(t, cat)
	defer srv.Close()
	s.oauth.cfg.Endpoint = oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/auth", TokenURL: googleToken.URL}
	email := "cli-" + uuid.NewString()[:8] + "@kodama.house"
	s.oauth.userinfo = func(context.Context, *oauth2.Token) (googleUser, error) {
		return googleUser{Email: email, EmailVerified: true, Name: "CLI Operator"}, nil
	}
	s.memoromeRoot = t.TempDir()

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	state := "abcdefghijklmnopqrst"
	start, err := noFollow.Get(srv.URL + "/auth/cli/start?redirect_uri=" + url.QueryEscape("http://127.0.0.1:9/callback") + "&state=" + state)
	if err != nil {
		t.Fatal(err)
	}
	start.Body.Close()
	if start.StatusCode != http.StatusFound {
		t.Fatalf("start %d", start.StatusCode)
	}
	var oauthState string
	for _, c := range start.Cookies() {
		if c.Name == stateCookie {
			oauthState, _, _ = strings.Cut(c.Value, "|")
		}
	}
	if oauthState == "" {
		t.Fatal("missing oauth state cookie")
	}

	cb, err := http.NewRequest(http.MethodGet, srv.URL+"/auth/google/callback?code=abc&state="+oauthState, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range start.Cookies() {
		cb.AddCookie(c)
	}
	cbRes, err := noFollow.Do(cb)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(cbRes.Body)
	cbRes.Body.Close()
	if cbRes.StatusCode != http.StatusOK {
		t.Fatalf("callback %d %s", cbRes.StatusCode, body)
	}
	if cbRes.Header.Get("Location") != "" {
		t.Fatalf("callback Location leaked the code: %s", cbRes.Header.Get("Location"))
	}
	dest := bounceURL(t, string(body))
	u, err := url.Parse(dest)
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() != "127.0.0.1" || u.Path != "/callback" {
		t.Fatalf("bounce destination %s", dest)
	}
	code := u.Query().Get("code")
	if code == "" || u.Query().Get("state") != state {
		t.Fatal("bounce missing code or state")
	}

	exBody, err := json.Marshal(map[string]string{"code": code, "state": state})
	if err != nil {
		t.Fatal(err)
	}
	ex, err := http.Post(srv.URL+"/auth/cli/exchange", "application/json", bytes.NewReader(exBody))
	if err != nil {
		t.Fatal(err)
	}
	var issued struct {
		Token     string `json:"token"`
		Email     string `json:"email"`
		ExpiresAt time.Time
	}
	if err := json.NewDecoder(ex.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	ex.Body.Close()
	if ex.StatusCode != http.StatusOK || issued.Email != email || issued.Token == "" {
		t.Fatalf("exchange %d %+v", ex.StatusCode, issued)
	}
	if strings.Contains(string(body), issued.Token) {
		t.Fatal("bounce page contains the bearer")
	}

	me, meBody := do(t, http.MethodGet, srv.URL+"/v1/me", issued.Token, nil)
	if me.StatusCode != http.StatusOK || meBody["email"] != email {
		t.Fatalf("me %d %v", me.StatusCode, meBody)
	}

	slug := "cli-" + uuid.NewString()[:8]
	createdRes, created := do(t, http.MethodPost, srv.URL+"/v1/admin/presences", issued.Token,
		map[string]string{"slug": slug, "display_name": "CLI", "notes": "kdctl"})
	if createdRes.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %v", createdRes.StatusCode, created)
	}
	id := created["id"].(string)
	t.Cleanup(func() { _ = cat.DeletePresence(context.Background(), id) })

	actRes, act := do(t, http.MethodGet, srv.URL+"/v1/admin/presences/"+id+"/activity", issued.Token, nil)
	if actRes.StatusCode != http.StatusOK {
		t.Fatalf("activity %d %v", actRes.StatusCode, act)
	}
	events, _ := act["events"].([]any)
	var actor string
	for _, raw := range events {
		ev, _ := raw.(map[string]any)
		if ev["kind"] == "created" {
			actor, _ = ev["actor"].(string)
		}
	}
	if actor != email {
		t.Fatalf("created actor = %q, want %s (%v)", actor, email, act)
	}

	// Change the signature's last character; "A" when it already ends in "A"
	// would be the same token, so pick another.
	last := "A"
	if strings.HasSuffix(issued.Token, "A") {
		last = "B"
	}
	forged := issued.Token[:len(issued.Token)-1] + last
	if resp, _ := do(t, http.MethodGet, srv.URL+"/v1/me", forged, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("forged bearer status %d", resp.StatusCode)
	}
	expired, _ := s.sessions.issueCLIToken(meBody["id"].(string), time.Now().Add(-48*time.Hour))
	if resp, _ := do(t, http.MethodGet, srv.URL+"/v1/me", expired, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired bearer status %d", resp.StatusCode)
	}
	if resp, body := do(t, http.MethodGet, srv.URL+"/v1/me", "test-admin", nil); resp.StatusCode != http.StatusOK || body["email"] != "admin-token" {
		t.Fatalf("admin token %d %v", resp.StatusCode, body)
	}

	rec := httptest.NewRecorder()
	s.sessions.issue(rec, meBody["id"].(string))
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/me", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	req.Header.Set("Authorization", "Bearer test-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var cookieMe map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&cookieMe)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || cookieMe["email"] != email {
		t.Fatalf("cookie should win over the admin bearer: %d %v", resp.StatusCode, cookieMe)
	}

	wrong, err := json.Marshal(map[string]string{"code": code, "state": "zzzzzzzzzzzzzzzz"})
	if err != nil {
		t.Fatal(err)
	}
	badEx, err := http.Post(srv.URL+"/auth/cli/exchange", "application/json", bytes.NewReader(wrong))
	if err != nil {
		t.Fatal(err)
	}
	badEx.Body.Close()
	if badEx.StatusCode != http.StatusUnauthorized {
		t.Fatalf("exchange with the wrong state: %d", badEx.StatusCode)
	}
}

func newOAuthServer(t *testing.T, cat *catalog.Store) (*Server, *httptest.Server) {
	t.Helper()
	cfg := &config.Config{
		Auth: config.AuthConfig{AdminToken: "test-admin"},
		Platform: config.PlatformConfig{
			PublicURL:         "http://localhost:8090",
			OAuthClientID:     "id",
			OAuthClientSecret: "secret",
			SessionSecret:     "s",
			AllowedDomains:    "kodama.house",
			JobToken:          "job-secret",
			EvalRunner:        "none",
		},
	}
	s, err := NewServer(cfg, cat)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	return s, srv
}

var bounceReplace = regexp.MustCompile(`location\.replace\((.*)\)`)

func bounceURL(t *testing.T, page string) string {
	t.Helper()
	m := bounceReplace.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no location.replace in %s", page)
	}
	var dest string
	if err := json.Unmarshal([]byte(m[1]), &dest); err != nil {
		t.Fatal(err)
	}
	return dest
}
