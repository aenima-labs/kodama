package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

type formScaleJSON struct {
	Min    int      `json:"min"`
	Max    int      `json:"max"`
	Labels []string `json:"labels,omitempty"`
	Format string   `json:"format,omitempty"`
}

type formItemJSON struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Response string `json:"response,omitempty"`
}

type formPartJSON struct {
	ID          string         `json:"id"`
	Instruction string         `json:"instruction,omitempty"`
	Scale       *formScaleJSON `json:"scale,omitempty"`
	Items       []formItemJSON `json:"items"`
}

type formPayload struct {
	Bank         string         `json:"bank"`
	Ref          string         `json:"ref"`
	Name         string         `json:"name"`
	ResponseType string         `json:"response_type,omitempty"`
	Scale        *formScaleJSON `json:"scale,omitempty"`
	Items        []formItemJSON `json:"items,omitempty"`
	Parts        []formPartJSON `json:"parts,omitempty"`
	Answered     int            `json:"answered"`
	Total        int            `json:"total"`
	NeedsSkip    string         `json:"needs_skip,omitempty"`
	NodeID       string         `json:"node_id,omitempty"`
}

func registerOnboardingRoutes(mux *http.ServeMux, cfg *config.Config, presenceRepo data.PresenceStore, eng *onboarding.Engine, memoromeRoot string) {
	resolve := func(w http.ResponseWriter, r *http.Request) (presenceID, slug string, ok bool) {
		if !hasValidDonorToken(r, cfg) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return "", "", false
		}
		slug = r.PathValue("slug")
		if !isValidSlug(slug) {
			http.Error(w, "invalid slug", http.StatusBadRequest)
			return "", "", false
		}
		presenceID, err := presenceRepo.ResolveSlug(r.Context(), slug)
		if err != nil {
			http.Error(w, "presence not found", http.StatusNotFound)
			return "", "", false
		}
		return presenceID, slug, true
	}

	mux.HandleFunc("GET /v1/presences/{slug}/onboarding", func(w http.ResponseWriter, r *http.Request) {
		presenceID, _, ok := resolve(w, r)
		if !ok {
			return
		}
		st, err := eng.Status(r.Context(), presenceID)
		if err != nil {
			http.Error(w, "onboarding status: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(st) //nolint:errcheck
	})

	mux.HandleFunc("GET /v1/presences/{slug}/onboarding/form", func(w http.ResponseWriter, r *http.Request) {
		presenceID, _, ok := resolve(w, r)
		if !ok {
			return
		}
		payload, code, err := buildFormPayload(r.Context(), eng, presenceID, r.URL.Query().Get("ref"))
		if err != nil {
			http.Error(w, err.Error(), code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(payload) //nolint:errcheck
	})

	mux.HandleFunc("POST /v1/presences/{slug}/onboarding/answer", func(w http.ResponseWriter, r *http.Request) {
		presenceID, slug, ok := resolve(w, r)
		if !ok {
			return
		}
		var req struct {
			Bank     string `json:"bank"`
			Ref      string `json:"ref"`
			ItemID   string `json:"item_id"`
			Response string `json:"response"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.Bank == "" {
			req.Bank = "instrument"
		}
		complete, err := eng.RecordAnswer(r.Context(), presenceID, "", req.Bank, req.Ref, req.ItemID, req.Response, "form")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if complete {
			if err := eng.RefreshPersonaSpec(r.Context(), presenceID, memoromeRoot, slug); err != nil {
				slog.Warn("persona spec refresh failed", "presence_id", presenceID, "err", err)
			}
		}
		item, hasNext, _ := eng.NextUnansweredItem(r.Context(), presenceID, req.Bank, req.Ref)
		st, _ := eng.Status(r.Context(), presenceID)
		w.Header().Set("Content-Type", "application/json")
		out := map[string]any{"recorded": true, "complete": complete, "status": st}
		if hasNext {
			out["next_item_id"] = item.ItemID
		}
		json.NewEncoder(w).Encode(out) //nolint:errcheck
	})

	mux.HandleFunc("POST /v1/presences/{slug}/onboarding/skip", func(w http.ResponseWriter, r *http.Request) {
		presenceID, _, ok := resolve(w, r)
		if !ok {
			return
		}
		var req struct {
			NodeID string `json:"node_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		tr, err := eng.SkipNode(r.Context(), presenceID, "", req.NodeID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		st, _ := eng.Status(r.Context(), presenceID)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"skipped":      true,
			"node_id":      tr.NodeID,
			"next_node_id": tr.NextNodeID,
			"status":       st,
		})
	})

	mux.HandleFunc("GET /v1/presences/{slug}/onboarding/ask", func(w http.ResponseWriter, r *http.Request) {
		presenceID, _, ok := resolve(w, r)
		if !ok {
			return
		}
		// node_id opens a step the donor already answered, to change it;
		// without it this is the current step.
		ask, err := eng.AskFor(r.Context(), presenceID, r.URL.Query().Get("node_id"))
		if err != nil {
			http.Error(w, err.Error(), askErrorStatus(err, http.StatusInternalServerError))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ask) //nolint:errcheck
	})

	mux.HandleFunc("POST /v1/presences/{slug}/onboarding/facts", func(w http.ResponseWriter, r *http.Request) {
		presenceID, _, ok := resolve(w, r)
		if !ok {
			return
		}
		var req struct {
			NodeID string            `json:"node_id"`
			Facts  map[string]string `json:"facts"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.Facts) == 0 {
			http.Error(w, "facts is required", http.StatusBadRequest)
			return
		}
		if err := eng.ReviseFacts(r.Context(), presenceID, "", req.NodeID, "form", req.Facts); err != nil {
			http.Error(w, err.Error(), askErrorStatus(err, http.StatusBadRequest))
			return
		}
		st, _ := eng.Status(r.Context(), presenceID)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
			"recorded": true,
			"status":   st,
		})
	})

	mux.HandleFunc("GET /v1/presences/{slug}/onboarding/persona-spec", func(w http.ResponseWriter, r *http.Request) {
		presenceID, _, ok := resolve(w, r)
		if !ok {
			return
		}
		scores, err := eng.ScorePresence(r.Context(), presenceID)
		if err != nil {
			http.Error(w, "score: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if scores.CompletedCount() == 0 {
			http.Error(w, "no completed instruments", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(scores) //nolint:errcheck
	})
}

// askErrorStatus maps "no ask is current" and "that step is still ahead"
// to 409, and anything else to fallback.
func askErrorStatus(err error, fallback int) int {
	if errors.Is(err, onboarding.ErrNoCurrentAsk) || errors.Is(err, onboarding.ErrNodeNotReached) {
		return http.StatusConflict
	}
	return fallback
}

func buildFormPayload(ctx context.Context, eng *onboarding.Engine, presenceID, ref string) (formPayload, int, error) {
	def := eng.Definition()
	facts, _ := func() (onboarding.Facts, error) {
		_, facts, _, err := eng.Frontier(ctx, presenceID)
		return facts, err
	}()
	pronouns := ""
	if facts != nil {
		pronouns = facts["pronouns"]
	}

	needsSkip := ""
	nodeID := ""
	bank := "instrument"
	if ref == "" {
		form, ok, err := eng.CurrentForm(ctx, presenceID)
		if err != nil {
			return formPayload{}, http.StatusInternalServerError, err
		}
		if !ok {
			return formPayload{}, http.StatusConflict, fmt.Errorf("no self-portrait form is current")
		}
		ref = form.Ref
		bank = form.Bank
		needsSkip = form.NeedsSkip
		nodeID = form.NodeID
	} else {
		if form, ok, err := eng.CurrentForm(ctx, presenceID); err == nil && ok && form.Ref == ref {
			needsSkip = form.NeedsSkip
			nodeID = form.NodeID
			bank = form.Bank
		}
	}

	if bank == "module" {
		mod, ok := def.Modules[ref]
		if !ok {
			return formPayload{}, http.StatusNotFound, fmt.Errorf("unknown module %q", ref)
		}
		responses, err := responsesFor(ctx, eng, presenceID, ref)
		if err != nil {
			return formPayload{}, http.StatusInternalServerError, err
		}
		items := make([]formItemJSON, 0, len(mod.Questions))
		for _, q := range mod.Questions {
			id := fmt.Sprint(q.ID)
			items = append(items, formItemJSON{ID: id, Text: q.Text, Response: responses[id]})
		}
		return formPayload{
			Bank: "module", Ref: ref, Name: mod.Name, ResponseType: "open",
			Items: items, Answered: len(responses), Total: mod.QuestionCount(),
			NeedsSkip: needsSkip, NodeID: nodeID,
		}, http.StatusOK, nil
	}

	inst, ok := def.Instruments[ref]
	if !ok {
		return formPayload{}, http.StatusNotFound, fmt.Errorf("unknown instrument %q", ref)
	}
	responses, err := responsesFor(ctx, eng, presenceID, ref)
	if err != nil {
		return formPayload{}, http.StatusInternalServerError, err
	}
	payload := formPayload{
		Bank: "instrument", Ref: ref, Name: inst.Name, ResponseType: inst.ResponseType,
		Answered: len(responses), Total: inst.ItemCount(),
		NeedsSkip: needsSkip, NodeID: nodeID,
		Scale: scaleJSON(inst.Scale),
	}
	if len(inst.Parts) > 0 {
		for _, part := range inst.Parts {
			p := formPartJSON{ID: part.ID, Instruction: part.Instruction, Scale: scaleJSON(&part.Scale)}
			for _, item := range part.Items {
				id := fmt.Sprint(item.ID)
				p.Items = append(p.Items, formItemJSON{
					ID: id, Text: substituteThirdPerson(item.Text, pronouns, inst.Scale),
					Response: responses[id],
				})
			}
			payload.Parts = append(payload.Parts, p)
		}
	} else {
		for _, item := range inst.Items {
			id := fmt.Sprint(item.ID)
			payload.Items = append(payload.Items, formItemJSON{
				ID: id, Text: substituteThirdPerson(item.Text, pronouns, inst.Scale),
				Response: responses[id],
			})
		}
	}
	return payload, http.StatusOK, nil
}

func responsesFor(ctx context.Context, eng *onboarding.Engine, presenceID, ref string) (map[string]string, error) {
	return eng.ItemResponses(ctx, presenceID, ref)
}

func scaleJSON(s *onboarding.Scale) *formScaleJSON {
	if s == nil {
		return nil
	}
	return &formScaleJSON{Min: s.Min, Max: s.Max, Labels: s.Labels, Format: s.Format}
}

// substituteThirdPerson rewrites PVQ "him/his/He" item text when the donor
// has recorded pronouns. Unknown/empty pronouns leave the YAML paraphrase.
func substituteThirdPerson(text, pronouns string, scale *onboarding.Scale) string {
	if scale == nil || scale.Format != "third_person" || strings.TrimSpace(pronouns) == "" {
		return text
	}
	p := strings.ToLower(pronouns)
	repl := func(he, him, his string) string {
		out := text
		out = strings.ReplaceAll(out, "He ", he+" ")
		out = strings.ReplaceAll(out, " he ", " "+strings.ToLower(he)+" ")
		out = strings.ReplaceAll(out, " him", " "+him)
		out = strings.ReplaceAll(out, " his", " "+his)
		out = strings.ReplaceAll(out, " him/her", " "+him)
		return out
	}
	switch {
	case strings.Contains(p, "she") || strings.Contains(p, "her"):
		return repl("She", "her", "her")
	case strings.Contains(p, "they") || strings.Contains(p, "them"):
		return repl("They", "them", "their")
	default:
		return text
	}
}
