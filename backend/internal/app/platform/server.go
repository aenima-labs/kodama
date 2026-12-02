// Package platform runs kodama-platform: the operator API over the Postgres
// catalog, Google OAuth sign-in with auto-registration for allowed email
// domains, and the Circumstances eval orchestrator. The platform UI is platform/frontend;
// both ship in one kodama-platform container, where the platform proxies here.
// kdctl (cmd/kdctl) calls this API with a bearer signed by the session
// secret for the same operator the browser session would be. It never
// touches kodama-api's SQLite.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/app/settingsutil"
	"github.com/aenimalabs/kodama/internal/buildinfo"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/errreport"
	"github.com/aenimalabs/kodama/internal/mail"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// Server holds the platform's dependencies.
type Server struct {
	cfg      *config.Config
	cat      *catalog.Store
	sessions *sessionManager
	oauth    *googleOAuth
	runner   evalRunner
	// jobServer reads pack indexes and case definitions. Locally it is the
	// same Circumstances catalogue that executes runs. On Cloud Run the
	// runner is the circumstances-run job, and this client calls the
	// circumstances-catalog service.
	jobServer    *httpRunner
	memoromeRoot string
	// templateVoids are onboarding/voids.yaml's entries, written into the
	// memorome of every presence registered here (scaffold.TemplateVoids).
	templateVoids []onboarding.VoidTemplate
	// mailer sends invite emails; nil when no SMTP host is configured.
	mailer mail.Sender
}

// Run starts kodama-platform and blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config) error {
	if cfg.DB.URL == "" {
		return errors.New("platform: database.url (Postgres catalog) is required")
	}
	cat, err := catalog.Open(ctx, cfg.DB.URL)
	if err != nil {
		return err
	}
	defer cat.Close()
	if err := settingsutil.BackfillCatalog(ctx, cfg, cat); err != nil {
		return fmt.Errorf("platform: backfill settings: %w", err)
	}

	srv, err := NewServer(cfg, cat)
	if err != nil {
		return err
	}
	port := cfg.Platform.Port
	if port == 0 {
		port = 8090
	}
	addr := fmt.Sprintf(":%d", port)
	httpSrv := &http.Server{
		Addr:         addr,
		Handler:      errreport.Middleware(srv.Handler()),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("platform server starting", "addr", addr, "public_url", cfg.Platform.PublicURL,
			"web_dir", cfg.Platform.WebDir, "eval_runner", cfg.Platform.EvalRunner,
			"eval_job_url", cfg.Platform.EvalJobURL)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	select {
	case err := <-errCh:
		return fmt.Errorf("platform server: %w", err)
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpSrv.Shutdown(shutCtx)
}

// NewServer wires the platform without listening (tests use Handler()).
func NewServer(cfg *config.Config, cat *catalog.Store) (*Server, error) {
	sessions, err := newSessionManager(cfg.Platform.SessionSecret, strings.HasPrefix(cfg.Platform.PublicURL, "https://"))
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:          cfg,
		cat:          cat,
		sessions:     sessions,
		memoromeRoot: config.MemoromeRoot(),
	}
	if s.templateVoids, err = loadTemplateVoids(onboarding.DefaultRoot()); err != nil {
		return nil, fmt.Errorf("platform: template voids: %w", err)
	}
	s.oauth = newGoogleOAuth(cfg.Platform)
	s.runner = newEvalRunner(cfg)
	s.jobServer = newJobServer(cfg)
	if s.mailer, err = newMailer(cfg.Platform); err != nil {
		return nil, fmt.Errorf("platform: invite email: %w", err)
	}
	return s, nil
}

// Handler builds the full route table.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"version": buildinfo.Version,
			"commit":  buildinfo.Commit,
			"time":    buildinfo.Time,
			"build":   buildinfo.String(),
		})
	})
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /ready", s.handleReady)
	mux.HandleFunc("GET /readyz", s.handleReady)

	s.registerAuthRoutes(mux)
	s.registerAdminRoutes(mux)
	s.registerPromptRoutes(mux, s.requireOperator)
	s.registerPublicRoutes(mux)
	s.registerEvalRoutes(mux)

	if s.cfg.Platform.WebDir != "" {
		mux.Handle("/", spaHandler(s.cfg.Platform.WebDir))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"service": "kodama-platform"})
		})
	}
	return withCORS(s.cfg.Platform.PublicURL, mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.cat.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "catalog unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<20))
	return dec.Decode(v)
}

// withCORS allows the public platform origin and local Next (localhost / 127.0.0.1
// with any port) to call the API with credentials.
func withCORS(publicURL string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (origin == publicURL || strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loadTemplateVoids reads voids.yaml with the onboarding definitions it
// refers to, validated as kodama-api validates them. A tree without
// onboarding definitions (a test binary run from its package directory)
// registers presences without template voids; definitions that are present
// but invalid stop the platform, as they stop kodama-api.
func loadTemplateVoids(root string) ([]onboarding.VoidTemplate, error) {
	if _, err := os.Stat(filepath.Join(root, "onboarding.yaml")); errors.Is(err, fs.ErrNotExist) {
		slog.Warn("platform: no onboarding definitions; presences get no template voids", "root", root)
		return nil, nil
	}
	return onboarding.LoadTemplateVoids(root)
}
