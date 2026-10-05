package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/aenimalabs/kodama/internal/buildinfo"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.cat.ListDevices(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []catalog.Device{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleRevokeDevice(w http.ResponseWriter, r *http.Request) {
	err := s.cat.RevokeDevice(r.Context(), r.PathValue("id"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found or already revoked")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePresenceEvalStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.cat.PresenceEvalStats(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handlePresenceSummary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := s.cat.GetPresence(r.Context(), id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{
		"build":    buildinfo.String(),
		"activity": s.activity(r, p, 10),
	}
	if body, status, err := s.kodamaGET(r, "/v1/admin/presences/"+url.PathEscape(p.Slug)+"/summary"); err != nil {
		out["runtime_error"] = err.Error()
	} else if status == http.StatusOK {
		var doc map[string]any
		if json.Unmarshal(body, &doc) == nil {
			for k, v := range doc {
				out[k] = v
			}
		}
	} else {
		out["runtime_error"] = string(body)
	}
	if settings, err := s.cat.ListPresenceSettings(r.Context(), id); err == nil {
		for _, row := range settings {
			if row.Active {
				out["settings"] = row
				out["prompt_shas"] = s.promptSHAs(r, row)
				break
			}
		}
	}
	if stats, err := s.cat.PresenceEvalStats(r.Context(), id); err == nil {
		out["evals"] = stats
	}
	if devices, err := s.cat.ListDevices(r.Context(), id); err == nil {
		if devices == nil {
			devices = []catalog.Device{}
		}
		out["devices"] = devices
	}
	out["attention"] = s.attention(r, p, out)
	if series, ok, err := s.promQuery(r.Context(), presenceTokenQuery(id)); err == nil && ok {
		out["token_series"] = json.RawMessage(series)
	}
	writeJSON(w, http.StatusOK, out)
}

func presenceTokenQuery(presenceID string) string {
	return `sum by (component, placement, kind) (increase(kodama_model_tokens_total{presence_id="` + presenceID + `"}[30d]))`
}

func (s *Server) promptSHAs(r *http.Request, row catalog.PresenceSettings) map[string]string {
	out := map[string]string{}
	// The document is JSON. Pins are read by the desk from settings.document;
	// sha is filled when the prompt body is in the catalog.
	var doc struct {
		Prompts struct {
			Friend        int `json:"friend"`
			Interviewer   int `json:"interviewer"`
			SchemaDefault int `json:"schema_default"`
		} `json:"prompts"`
	}
	if json.Unmarshal(row.Document, &doc) != nil {
		return out
	}
	for name, version := range map[string]int{
		"friend": doc.Prompts.Friend, "interviewer": doc.Prompts.Interviewer, "schema_default": doc.Prompts.SchemaDefault,
	} {
		if version <= 0 {
			continue
		}
		pv, err := s.cat.GetPrompt(r.Context(), name, version)
		if err != nil {
			continue
		}
		out[name] = promptSHA(pv.Body)
	}
	return out
}

func (s *Server) attention(r *http.Request, p catalog.Presence, summary map[string]any) []map[string]string {
	var items []map[string]string
	add := func(kind, message string) {
		items = append(items, map[string]string{"kind": kind, "message": message})
	}
	if runtime, ok := summary["runtime"].(map[string]any); ok {
		if n, ok := runtime["stale_sessions"].(float64); ok && n > 0 {
			add("stale_session", "A session is still open but has stopped heartbeating.")
		}
		if data, ok := runtime["data"].(map[string]any); ok {
			if n, ok := data["backlog"].(float64); ok && n > 0 {
				add("compile_backlog", "Sessions are waiting for the memorizer.")
			}
		}
	}
	if updated, ok := summary["onboarding_updated_at"].(string); ok && updated != "" {
		if t, err := time.Parse(time.RFC3339, updated); err == nil && time.Since(t) > 7*24*time.Hour {
			if ob, ok := summary["onboarding"].(map[string]any); ok {
				if complete, _ := ob["complete"].(bool); !complete && p.Status == catalog.StatusActive {
					add("onboarding_stalled", "Onboarding has not moved in more than a week.")
				}
			}
		}
	}
	invites, _ := s.cat.ListInvites(r.Context(), p.ID)
	for _, inv := range invites {
		if inv.Status == catalog.InvitePending && time.Now().After(inv.ExpiresAt) {
			add("invite_expired", "A pending invite has expired.")
			break
		}
	}
	runs, _ := s.cat.ListEvalRuns(r.Context(), p.ID, 2)
	if len(runs) == 2 && runs[0].PackID == runs[1].PackID && runs[0].NCases > 0 && runs[1].NCases > 0 {
		if float64(runs[0].NPass)/float64(runs[0].NCases) < float64(runs[1].NPass)/float64(runs[1].NCases) {
			add("eval_regressed", "The latest eval run passed fewer cases than the one before it.")
		}
	}
	for _, name := range provider.ExhaustedProviders(r.Context(), s.cfg) {
		add("billing", name+" credits look exhausted.")
	}
	if items == nil {
		items = []map[string]string{}
	}
	return items
}

type activityItem struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Actor   string    `json:"actor,omitempty"`
	Summary string    `json:"summary"`
	Ref     string    `json:"ref,omitempty"`
}

func (s *Server) handlePresenceActivity(w http.ResponseWriter, r *http.Request) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": s.activity(r, p, 200)})
}

func (s *Server) activity(r *http.Request, p catalog.Presence, limit int) []activityItem {
	var items []activityItem
	if rows, err := s.cat.ListAudit(r.Context(), p.ID, limit); err == nil {
		for _, e := range rows {
			items = append(items, activityItem{At: e.CreatedAt, Kind: e.Action, Actor: e.Actor, Summary: e.Action, Ref: e.ID})
		}
	}
	if invites, err := s.cat.ListInvites(r.Context(), p.ID); err == nil {
		for _, inv := range invites {
			if inv.ConsumedAt != nil {
				items = append(items, activityItem{At: *inv.ConsumedAt, Kind: "invite_consumed", Summary: inv.Role + " invite used"})
			}
		}
	}
	if runs, err := s.cat.ListEvalRuns(r.Context(), p.ID, limit); err == nil {
		for _, run := range runs {
			at := run.CreatedAt
			if run.FinishedAt != nil {
				at = *run.FinishedAt
			}
			items = append(items, activityItem{At: at, Kind: "eval_run", Summary: run.PackID + " " + run.Status, Ref: run.ID})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []activityItem{}
	}
	return items
}

func (s *Server) proxyPresence(w http.ResponseWriter, r *http.Request, suffix string) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	path := suffix
	if q := r.URL.RawQuery; q != "" {
		path += "?" + q
	}
	s.proxyKodamaGET(w, r, "/v1/admin/presences/"+url.PathEscape(p.Slug)+path, "presence data")
}

func (s *Server) handleMemoromeTree(w http.ResponseWriter, r *http.Request) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	s.proxyKodamaGET(w, r, "/v1/memoromes/"+url.PathEscape(p.Slug)+"/tree", "memorome tree")
}

func (s *Server) handleMemoromeFile(w http.ResponseWriter, r *http.Request) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	s.proxyKodamaGET(w, r, "/v1/memoromes/"+url.PathEscape(p.Slug)+"/file?"+r.URL.RawQuery, "memorome file")
}

func (s *Server) handleMemoromeMedia(w http.ResponseWriter, r *http.Request) {
	p, err := s.cat.GetPresence(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "presence not found")
		return
	}
	s.proxyKodamaGET(w, r, "/v1/memoromes/"+url.PathEscape(p.Slug)+"/media", "memorome media")
}

func (s *Server) handleMemoromeLog(w http.ResponseWriter, r *http.Request) {
	s.proxyPresence(w, r, "/memorome/log")
}

func (s *Server) handleOnboarding(w http.ResponseWriter, r *http.Request) {
	s.proxyPresence(w, r, "/onboarding")
}

func (s *Server) handleOnboardingFacts(w http.ResponseWriter, r *http.Request) {
	s.proxyPresence(w, r, "/onboarding/facts")
}

func (s *Server) handleOnboardingVisits(w http.ResponseWriter, r *http.Request) {
	s.proxyPresence(w, r, "/onboarding/visits")
}

func (s *Server) handleOnboardingResponses(w http.ResponseWriter, r *http.Request) {
	s.proxyPresence(w, r, "/onboarding/responses")
}

func promptSHA(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:8])
}

type capture struct {
	header http.Header
	status int
	body   []byte
	err    error
}

func (c *capture) Header() http.Header {
	if c.header == nil {
		c.header = http.Header{}
	}
	return c.header
}

func (c *capture) WriteHeader(status int) { c.status = status }

func (c *capture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.body = append(c.body, b...)
	return len(b), nil
}

func (s *Server) kodamaGET(r *http.Request, apiPath string) ([]byte, int, error) {
	// Reuse the proxy's auth but capture the body for the summary merge.
	rec := &capture{header: http.Header{}}
	s.proxyKodamaGET(rec, r, apiPath, "summary")
	return rec.body, rec.status, rec.err
}
