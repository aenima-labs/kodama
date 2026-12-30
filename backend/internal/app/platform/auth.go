package platform

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	sessionCookie = "kodama_platform_session"
	stateCookie   = "kodama_platform_oauth_state"
	sessionTTL    = 7 * 24 * time.Hour
	// cliTokenTTL is shorter than the browser cookie: a leaked bearer dies
	// overnight, and `kdctl login` mints another. It is not a shared secret.
	cliTokenTTL = 24 * time.Hour
	cliCodeTTL  = 60 * time.Second
)

type ctxKey int

const operatorKey ctxKey = iota

// ---- Sessions ---------------------------------------------------------------

// sessionManager signs `operatorID.expiryUnix` with HMAC-SHA256 in a cookie.
type sessionManager struct {
	key    []byte
	secure bool
}

func newSessionManager(secret string, secure bool) (*sessionManager, error) {
	key := []byte(secret)
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		slog.Warn("platform.session_secret is empty; sessions will not survive a restart")
	}
	return &sessionManager{key: key, secure: secure}, nil
}

func (m *sessionManager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *sessionManager) issue(w http.ResponseWriter, operatorID string) {
	exp := time.Now().Add(sessionTTL).Unix()
	payload := operatorID + "." + strconv.FormatInt(exp, 10)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    payload + "." + m.sign(payload),
		Path:     "/",
		Expires:  time.Unix(exp, 0),
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (m *sessionManager) clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: m.secure, SameSite: http.SameSiteLaxMode,
	})
}

// operatorID returns the signed-in operator id from the cookie, or "".
func (m *sessionManager) operatorID(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return ""
	}
	payload := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(m.sign(payload)), []byte(parts[2])) {
		return ""
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return ""
	}
	return parts[0]
}

// issueCLIToken signs a bearer for one operator. The payload starts with
// "cli." so a session cookie cannot be replayed as a bearer.
func (m *sessionManager) issueCLIToken(operatorID string, now time.Time) (string, time.Time) {
	exp := now.Add(cliTokenTTL)
	payload := "cli." + operatorID + "." + strconv.FormatInt(exp.Unix(), 10)
	return payload + "." + m.sign(payload), exp
}

// cliOperatorID verifies a bearer from issueCLIToken. An expired, forged, or
// cookie-shaped value returns "".
func (m *sessionManager) cliOperatorID(token string, now time.Time) string {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "cli" || parts[1] == "" {
		return ""
	}
	payload := parts[0] + "." + parts[1] + "." + parts[2]
	if !hmac.Equal([]byte(m.sign(payload)), []byte(parts[3])) {
		return ""
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || now.Unix() > exp {
		return ""
	}
	return parts[1]
}

// issueCLICode signs a one-minute code bound to the CLI's state. The platform
// puts it in the loopback page; exchange checks the same state.
func (m *sessionManager) issueCLICode(operatorID, state string, now time.Time) string {
	exp := now.Add(cliCodeTTL)
	payload := "code." + operatorID + "." + strconv.FormatInt(exp.Unix(), 10) + "." + state
	return payload + "." + m.sign(payload)
}

// cliCodeOperatorID verifies a code from issueCLICode for this state.
func (m *sessionManager) cliCodeOperatorID(code, state string, now time.Time) string {
	parts := strings.Split(code, ".")
	if len(parts) != 5 || parts[0] != "code" || parts[1] == "" || state == "" || parts[3] != state {
		return ""
	}
	payload := strings.Join(parts[:4], ".")
	if !hmac.Equal([]byte(m.sign(payload)), []byte(parts[4])) {
		return ""
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || now.Unix() > exp {
		return ""
	}
	return parts[1]
}

// loopbackRedirect accepts only the CLI's own callback. Anything else would
// be an open redirect carrying the one-time code.
func loopbackRedirect(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() == "" {
		return errLoopbackRedirect
	}
	host := u.Hostname()
	if (host != "127.0.0.1" && host != "localhost") || u.EscapedPath() != "/callback" || strings.Contains(raw, "|") {
		return errLoopbackRedirect
	}
	return nil
}

var errLoopbackRedirect = errors.New("redirect_uri must be http://127.0.0.1:<port>/callback or http://localhost:<port>/callback")

// cliHandoff parses the CLI half of the OAuth state cookie:
// "{googleState}|cli|{cliState}|{redirectURI}".
func cliHandoff(rest string) (cliState, redirect string, ok bool) {
	body, found := strings.CutPrefix(rest, "cli|")
	if !found {
		return "", "", false
	}
	cliState, redirect, found = strings.Cut(body, "|")
	if !found || !validCLIState(cliState) || loopbackRedirect(redirect) != nil {
		return "", "", false
	}
	return cliState, redirect, true
}

func validCLIState(state string) bool {
	if len(state) < 16 || len(state) > 128 {
		return false
	}
	for _, r := range state {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// writeCLIBounce sends the browser to the CLI's loopback with a one-time
// code. The code is in the page, not a Location header, so it stays out of
// the platform access log.
func writeCLIBounce(w http.ResponseWriter, redirect, code, state string) {
	if err := loopbackRedirect(redirect); err != nil {
		writeError(w, http.StatusBadRequest, errLoopbackRedirect.Error())
		return
	}
	u, err := url.Parse(redirect)
	if err != nil {
		writeError(w, http.StatusBadRequest, errLoopbackRedirect.Error())
		return
	}
	q := u.Query()
	q.Set("code", code)
	q.Set("state", state)
	u.RawQuery = q.Encode()
	dest, err := json.Marshal(u.String())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sign in failed")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "<!doctype html>\n<meta charset=\"utf-8\">\n<title>kdctl</title>\n<p>Signed in. You can close this window.</p>\n<script>location.replace(%s);</script>\n", dest)
}

// ---- Google OAuth -------------------------------------------------------------

type googleOAuth struct {
	cfg            *oauth2.Config
	allowedDomains []string
	allowedEmails  []string
	allowAny       bool
	// userinfo is overridable in tests.
	userinfo func(ctx context.Context, tok *oauth2.Token) (googleUser, error)
}

type googleUser struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
	HD            string `json:"hd"`
}

func newGoogleOAuth(p config.PlatformConfig) *googleOAuth {
	g := &googleOAuth{
		allowedDomains: p.AllowedDomainList(),
		allowedEmails:  p.AllowedEmailList(),
		allowAny:       p.DevAllowAny,
	}
	if p.OAuthClientID != "" {
		g.cfg = &oauth2.Config{
			ClientID:     p.OAuthClientID,
			ClientSecret: p.OAuthClientSecret,
			Endpoint:     google.Endpoint,
			RedirectURL:  strings.TrimRight(p.PublicURL, "/") + "/auth/google/callback",
			Scopes:       []string{"openid", "email", "profile"},
		}
	}
	g.userinfo = fetchGoogleUserinfo
	if g.allowAny {
		slog.Warn("platform.dev_allow_any is set: any Google account can sign in. Local dev only.")
	}
	return g
}

func fetchGoogleUserinfo(ctx context.Context, tok *oauth2.Token) (googleUser, error) {
	client := oauth2.NewClient(ctx, oauth2.StaticTokenSource(tok))
	resp, err := client.Get("https://openidconnect.googleapis.com/v1/userinfo")
	if err != nil {
		return googleUser{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return googleUser{}, fmt.Errorf("userinfo: status %d", resp.StatusCode)
	}
	var u googleUser
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return googleUser{}, err
	}
	return u, nil
}

// allowed applies the auto-registration rule: a verified Google primary whose
// email is listed, or whose domain (or Workspace `hd`) is on the domain
// allowlist. `hd` covers Workspace directory aliases after a successful
// primary login; Gmail send-as aliases never reach this check — Google
// rejects them at account lookup — so those operators must be listed by
// primary email.
func (g *googleOAuth) allowed(u googleUser) bool {
	if !u.EmailVerified {
		return false
	}
	if g.allowAny {
		return true
	}
	email := strings.ToLower(u.Email)
	for _, e := range g.allowedEmails {
		if email == e {
			return true
		}
	}
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	domain := email[at+1:]
	for _, d := range g.allowedDomains {
		if domain == d || strings.ToLower(u.HD) == d {
			return true
		}
	}
	return false
}

func randomState() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- Routes -------------------------------------------------------------------

func (s *Server) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/cli/start", func(w http.ResponseWriter, r *http.Request) {
		if s.oauth.cfg == nil {
			writeError(w, http.StatusNotImplemented, "google oauth is not configured (platform.oauth_client_id)")
			return
		}
		redirect := r.URL.Query().Get("redirect_uri")
		if err := loopbackRedirect(redirect); err != nil {
			writeError(w, http.StatusBadRequest, errLoopbackRedirect.Error())
			return
		}
		cliState := r.URL.Query().Get("state")
		if !validCLIState(cliState) {
			writeError(w, http.StatusBadRequest, "state is required")
			return
		}
		googleState := randomState()
		http.SetCookie(w, &http.Cookie{
			Name: stateCookie, Value: googleState + "|cli|" + cliState + "|" + redirect, Path: "/", MaxAge: 600,
			HttpOnly: true, Secure: s.sessions.secure, SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, s.oauth.cfg.AuthCodeURL(googleState, oauth2.AccessTypeOnline), http.StatusFound)
	})

	mux.HandleFunc("POST /auth/cli/exchange", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Code  string `json:"code"`
			State string `json:"state"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		id := s.sessions.cliCodeOperatorID(req.Code, req.State, time.Now())
		if id == "" {
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		op, err := s.cat.GetOperator(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		tok, exp := s.sessions.issueCLIToken(op.ID, time.Now())
		slog.Info("platform cli token issued", "email", op.Email, "id", op.ID, "expires", exp.UTC().Format(time.RFC3339))
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{
			"token": tok, "email": op.Email, "expires_at": exp.UTC(),
		})
	})

	mux.HandleFunc("GET /auth/google", func(w http.ResponseWriter, r *http.Request) {
		if s.oauth.cfg == nil {
			writeError(w, http.StatusNotImplemented, "google oauth is not configured (platform.oauth_client_id)")
			return
		}
		state := randomState()
		next := r.URL.Query().Get("next")
		if !localPath(next) {
			next = "/"
		}
		http.SetCookie(w, &http.Cookie{
			Name: stateCookie, Value: state + "|" + next, Path: "/", MaxAge: 600,
			HttpOnly: true, Secure: s.sessions.secure, SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, s.oauth.cfg.AuthCodeURL(state, oauth2.AccessTypeOnline), http.StatusFound)
	})

	mux.HandleFunc("GET /auth/google/callback", func(w http.ResponseWriter, r *http.Request) {
		if s.oauth.cfg == nil {
			writeError(w, http.StatusNotImplemented, "google oauth is not configured")
			return
		}
		c, err := r.Cookie(stateCookie)
		if err != nil {
			writeError(w, http.StatusBadRequest, "missing oauth state")
			return
		}
		state, rest, _ := strings.Cut(c.Value, "|")
		if r.URL.Query().Get("state") != state {
			writeError(w, http.StatusBadRequest, "oauth state mismatch")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: "", Path: "/", MaxAge: -1})
		if e := r.URL.Query().Get("error"); e != "" {
			writeError(w, http.StatusUnauthorized, "google sign-in refused: "+e)
			return
		}
		tok, err := s.oauth.cfg.Exchange(r.Context(), r.URL.Query().Get("code"))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "oauth exchange failed: "+err.Error())
			return
		}
		u, err := s.oauth.userinfo(r.Context(), tok)
		if err != nil {
			writeError(w, http.StatusBadGateway, "google userinfo failed: "+err.Error())
			return
		}
		op, status, msg := s.signIn(r.Context(), u)
		if status != http.StatusOK {
			writeError(w, status, msg)
			return
		}
		if cliState, redirect, ok := cliHandoff(rest); ok {
			writeCLIBounce(w, redirect, s.sessions.issueCLICode(op.ID, cliState, time.Now()), cliState)
			return
		}
		s.sessions.issue(w, op.ID)
		next := rest
		if !localPath(next) {
			next = "/"
		}
		http.Redirect(w, r, next, http.StatusFound)
	})

	mux.HandleFunc("POST /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		s.sessions.clear(w)
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /v1/me", func(w http.ResponseWriter, r *http.Request) {
		op, ok := s.currentOperator(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		writeJSON(w, http.StatusOK, op)
	})
}

// signIn applies the allowlist and upserts the operator row.
func (s *Server) signIn(ctx context.Context, u googleUser) (catalog.Operator, int, string) {
	if !s.oauth.allowed(u) {
		slog.Warn("platform sign-in refused", "email", u.Email, "hd", u.HD, "verified", u.EmailVerified)
		return catalog.Operator{}, http.StatusForbidden,
			"this Google account is not on an allowed domain (" + strings.Join(s.oauth.allowedDomains, ", ") +
				") or allowed email list"
	}
	op, err := s.cat.UpsertOperator(ctx, u.Email, u.Name, u.Picture)
	if err != nil {
		return catalog.Operator{}, http.StatusInternalServerError, "register operator: " + err.Error()
	}
	slog.Info("platform operator signed in", "email", op.Email, "id", op.ID)
	return op, http.StatusOK, ""
}

// currentOperator resolves the session cookie, then a kdctl bearer signed with
// the same session secret (the operator row, same permissions as the browser),
// then a static admin bearer (auth.admin_token) for local tests. The admin
// bearer is empty on GCP. kdctl never sends it.
func (s *Server) currentOperator(r *http.Request) (catalog.Operator, bool) {
	if op, ok := r.Context().Value(operatorKey).(catalog.Operator); ok {
		return op, true
	}
	if id := s.sessions.operatorID(r); id != "" {
		op, err := s.cat.GetOperator(r.Context(), id)
		if err == nil {
			return op, true
		}
	}
	if id := s.sessions.cliOperatorID(bearerToken(r), time.Now()); id != "" {
		op, err := s.cat.GetOperator(r.Context(), id)
		if err == nil {
			return op, true
		}
	}
	if tok := bearerToken(r); tok != "" && s.cfg.Auth.AdminToken != "" && tok == s.cfg.Auth.AdminToken {
		return catalog.Operator{ID: "admin-token", Email: "admin-token", Name: "admin token", Role: "admin"}, true
	}
	return catalog.Operator{}, false
}

// requireOperator gates a handler behind a signed-in operator.
func (s *Server) requireOperator(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		op, ok := s.currentOperator(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), operatorKey, op)))
	}
}

func operatorFrom(r *http.Request) catalog.Operator {
	op, _ := r.Context().Value(operatorKey).(catalog.Operator)
	return op
}

func bearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return ""
	}
	return auth[len(prefix):]
}

var errNoJobToken = errors.New("platform.job_token is empty")

// requireJobToken gates the job-token callbacks under /v1/eval-runs/{id}.
// Circumstances runs post to /v1/eval-provider/runs/{id}/events with a
// per-run capability instead.
func (s *Server) requireJobToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Platform.JobToken == "" {
			writeError(w, http.StatusNotImplemented, errNoJobToken.Error())
			return
		}
		if bearerToken(r) != s.cfg.Platform.JobToken {
			writeError(w, http.StatusUnauthorized, "invalid job token")
			return
		}
		next(w, r)
	}
}

// localPath reports whether next is a path on this site. "//host" and "/\\host"
// start with a slash, but browsers read them as another site.
func localPath(next string) bool {
	return strings.HasPrefix(next, "/") && !strings.HasPrefix(next, "//") && !strings.ContainsAny(next, "\\\r\n\t")
}
