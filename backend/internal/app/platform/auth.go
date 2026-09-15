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
	mux.HandleFunc("GET /auth/google", func(w http.ResponseWriter, r *http.Request) {
		if s.oauth.cfg == nil {
			writeError(w, http.StatusNotImplemented, "google oauth is not configured (platform.oauth_client_id)")
			return
		}
		state := randomState()
		next := r.URL.Query().Get("next")
		if next == "" || !strings.HasPrefix(next, "/") {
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
		state, next, _ := strings.Cut(c.Value, "|")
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
		s.sessions.issue(w, op.ID)
		if next == "" {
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

// currentOperator resolves the session cookie, or a static admin bearer
// (auth.admin_token) which acts as a synthetic operator for CLI/tests.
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

// requireJobToken gates the gears job callbacks.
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
