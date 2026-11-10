package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// fixtureResult is what POST /v1/admin/presences/{slug}/fixtures/{name}
// returns. Status is the catalog status the fixture asks for; the platform
// applies it, since presence status lives only in the catalog.
type fixtureResult struct {
	Slug        string            `json:"slug"`
	PresenceID  string            `json:"presence_id"`
	Fixture     string            `json:"fixture"`
	DisplayName string            `json:"display_name"`
	Status      string            `json:"status,omitempty"`
	Facts       map[string]string `json:"facts"`
	Responses   int               `json:"responses"`
	Onboarding  onboarding.Status `json:"onboarding"`
}

// registerFixtureRoutes serves the operator fixture reset. The fixture data
// is onboarding/fixtures/<name>.yaml in the image, so a persona rename is a
// data edit there.
func registerFixtureRoutes(mux *http.ServeMux, cfg *config.Config, presences data.PresenceStore, eng *onboarding.Engine, onboardingRoot, memoromeRoot string) {
	mux.HandleFunc("POST /v1/admin/presences/{slug}/fixtures/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		name := r.PathValue("name")
		pf, responses, err := onboarding.LoadPresenceFixture(onboardingRoot, name, p.Slug)
		if errors.Is(err, onboarding.ErrNoFixture) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := presences.UpdateDisplayName(r.Context(), p.ID, pf.DisplayName); err != nil {
			http.Error(w, "display name: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err := eng.ApplyCompleted(r.Context(), p.ID, "fixture:"+name, pf.Facts, responses); err != nil {
			http.Error(w, "onboarding: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err := eng.RefreshPersonaSpec(r.Context(), p.ID, memoromeRoot, p.Slug); err != nil {
			slog.Warn("persona spec refresh failed", "presence_id", p.ID, "err", err)
		}
		st, err := eng.Status(r.Context(), p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		count := 0
		for _, items := range responses {
			count += len(items)
		}
		slog.Info("fixture applied", "slug", p.Slug, "fixture", name, "display_name", pf.DisplayName)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(fixtureResult{
			Slug: p.Slug, PresenceID: p.ID, Fixture: name,
			DisplayName: pf.DisplayName, Status: pf.Status,
			Facts: pf.Facts, Responses: count, Onboarding: st,
		})
	})
}
