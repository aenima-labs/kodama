package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

func registerAdminPresenceRoutes(mux *http.ServeMux, cfg *config.Config, db *data.DB, presences data.PresenceStore, engine *onboarding.Engine) {
	sessions := data.NewSessionRepo(db)
	logs := data.NewMemoromeLogRepo(db)

	mux.HandleFunc("GET /v1/admin/presences/{slug}/summary", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		runtime, err := sessions.PresenceRuntime(r.Context(), p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fillFileStats(config.MemoromeRoot(), p.Slug, &runtime)
		status, err := engine.Status(r.Context(), p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sections := onboardingSections(r, db, p.ID)
		var updated *time.Time
		var updatedUnix sql.NullInt64
		_ = db.QueryRow(r.Context(), `SELECT updated_at FROM onboarding_state WHERE presence_id = ?`, p.ID).Scan(&updatedUnix)
		if updatedUnix.Valid {
			t := time.Unix(updatedUnix.Int64, 0).UTC()
			updated = &t
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"runtime":               runtime,
			"onboarding":            status,
			"onboarding_updated_at": updated,
			"sections":              sections,
		})
	})

	mux.HandleFunc("GET /v1/admin/sessions/usage", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		totals, err := sessions.SumSessionUsage(r.Context(), r.URL.Query()["session_id"])
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(totals)
	})

	mux.HandleFunc("GET /v1/admin/presences/{slug}/memorome/log", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		entries, err := logs.Recent(r.Context(), p.ID, 200)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if entries == nil {
			entries = []data.MemoromeLogEntry{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"entries": entries})
	})

	mux.HandleFunc("GET /v1/admin/presences/{slug}/onboarding", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		status, err := engine.Status(r.Context(), p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status)
	})

	mux.HandleFunc("GET /v1/admin/presences/{slug}/onboarding/facts", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		rows, err := db.Query(r.Context(), `
			SELECT key, value, source, recorded_at FROM onboarding_facts
			WHERE presence_id = ?
			  AND id IN (SELECT MAX(id) FROM onboarding_facts WHERE presence_id = ? GROUP BY key)
			ORDER BY key`, p.ID, p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		type fact struct {
			Key        string `json:"key"`
			Value      string `json:"value"`
			Source     string `json:"source"`
			RecordedAt string `json:"recorded_at"`
		}
		var out []fact
		for rows.Next() {
			var f fact
			var at int64
			if err := rows.Scan(&f.Key, &f.Value, &f.Source, &at); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			f.RecordedAt = time.Unix(at, 0).UTC().Format(time.RFC3339)
			out = append(out, f)
		}
		if out == nil {
			out = []fact{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"facts": out})
	})

	mux.HandleFunc("GET /v1/admin/presences/{slug}/onboarding/visits", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		rows, err := db.Query(r.Context(), `
			SELECT section, node_id, entered_at, exited_at, COALESCE(outcome,'')
			FROM onboarding_node_visits WHERE presence_id = ?
			ORDER BY entered_at`, p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		type visit struct {
			Section   string  `json:"section"`
			NodeID    string  `json:"node_id"`
			EnteredAt string  `json:"entered_at"`
			ExitedAt  *string `json:"exited_at,omitempty"`
			Outcome   string  `json:"outcome"`
		}
		var out []visit
		for rows.Next() {
			var v visit
			var entered int64
			var exited sql.NullInt64
			if err := rows.Scan(&v.Section, &v.NodeID, &entered, &exited, &v.Outcome); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			v.EnteredAt = time.Unix(entered, 0).UTC().Format(time.RFC3339)
			if exited.Valid {
				s := time.Unix(exited.Int64, 0).UTC().Format(time.RFC3339)
				v.ExitedAt = &s
			}
			out = append(out, v)
		}
		if out == nil {
			out = []visit{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"visits": out})
	})

	mux.HandleFunc("GET /v1/admin/presences/{slug}/onboarding/responses", func(w http.ResponseWriter, r *http.Request) {
		if !hasValidAdminToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		p, ok := adminPresence(w, r, presences)
		if !ok {
			return
		}
		rows, err := db.Query(r.Context(), `
			SELECT instrument_id, item_id, response, source, recorded_at
			FROM questionnaire_responses WHERE presence_id = ?
			ORDER BY instrument_id, item_id`, p.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		type row struct {
			Instrument string `json:"instrument_id"`
			Item       string `json:"item_id"`
			Response   string `json:"response"`
			Source     string `json:"source"`
			RecordedAt string `json:"recorded_at"`
		}
		var out []row
		for rows.Next() {
			var item row
			var at int64
			if err := rows.Scan(&item.Instrument, &item.Item, &item.Response, &item.Source, &at); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			item.RecordedAt = time.Unix(at, 0).UTC().Format(time.RFC3339)
			out = append(out, item)
		}
		if out == nil {
			out = []row{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"responses": out})
	})
}

func adminPresence(w http.ResponseWriter, r *http.Request, presences data.PresenceStore) (data.Presence, bool) {
	slug := r.PathValue("slug")
	if !isValidSlug(slug) {
		http.Error(w, "invalid slug", http.StatusBadRequest)
		return data.Presence{}, false
	}
	p, err := presences.GetBySlug(r.Context(), slug)
	if err != nil {
		http.Error(w, "presence not found", http.StatusNotFound)
		return data.Presence{}, false
	}
	return p, true
}

func fillFileStats(root, slug string, runtime *data.RuntimeSummary) {
	entries, err := buildMemoromeTree(root, slug)
	if err != nil {
		return
	}
	for _, e := range entries {
		switch e.Section {
		case "raw":
			runtime.Data.RawFiles++
			runtime.Data.RawBytes += e.SizeB
		case "compiled":
			runtime.Data.CompiledFiles++
			runtime.Data.CompiledBytes += e.SizeB
		}
	}
}

type sectionTiming struct {
	Section   string `json:"section"`
	Seconds   int    `json:"seconds"`
	Completed int    `json:"completed"`
	Skipped   int    `json:"skipped"`
	Abandoned int    `json:"abandoned"`
}

func onboardingSections(r *http.Request, db *data.DB, presenceID string) []sectionTiming {
	rows, err := db.Query(r.Context(), `
		SELECT section,
		       COALESCE(SUM(CASE WHEN exited_at IS NOT NULL THEN exited_at - entered_at ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN outcome = 'completed' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN outcome = 'skipped' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN outcome = 'abandoned' THEN 1 ELSE 0 END), 0)
		FROM onboarding_node_visits WHERE presence_id = ?
		GROUP BY section ORDER BY MIN(entered_at)`, presenceID)
	if err != nil {
		return []sectionTiming{}
	}
	defer rows.Close()
	var out []sectionTiming
	for rows.Next() {
		var s sectionTiming
		var seconds, completed, skipped, abandoned int64
		if err := rows.Scan(&s.Section, &seconds, &completed, &skipped, &abandoned); err != nil {
			return out
		}
		s.Seconds = int(seconds)
		s.Completed = int(completed)
		s.Skipped = int(skipped)
		s.Abandoned = int(abandoned)
		out = append(out, s)
	}
	if out == nil {
		out = []sectionTiming{}
	}
	return out
}
