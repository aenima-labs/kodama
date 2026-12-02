package platform

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/memorome/scaffold"
)

const inviteTTL = 7 * 24 * time.Hour

func isValidSlug(slug string) bool {
	if len(slug) == 0 || len(slug) > 100 {
		return false
	}
	for _, ch := range slug {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

// registerAdminRoutes wires the operator-only catalog API.
//
//	GET    /v1/admin/presences                  — real presences with status/notes
//	POST   /v1/admin/presences                  — register {slug, display_name, notes}
//	GET    /v1/admin/presences/{id}             — presence + invites + keys
//	PATCH  /v1/admin/presences/{id}             — {display_name?, status?, notes?}
//	POST   /v1/admin/presences/{id}/rename      — {slug}; copies the memorome folder
//	POST   /v1/admin/presences/{id}/sessions/delete — {listener_id?, from?, until?, delete?}; kodama-api deletes, audited
//	POST   /v1/admin/presences/{id}/activate
//	DELETE /v1/admin/presences/{id}
//	GET    /v1/admin/presences/{id}/invites
//	POST   /v1/admin/presences/{id}/invites     — {role}
//	POST   /v1/admin/invites/{id}/email         — {to, note?}; emails the link
//	GET    /v1/admin/presences/{id}/keys
//	POST   /v1/admin/presences/{id}/keys        — {uid, public_id, label}
//	POST   /v1/admin/keys/{id}/revoke
//	PATCH  /v1/admin/keys/{id}                  — {label}
//	GET    /v1/admin/operators
func (s *Server) registerAdminRoutes(mux *http.ServeMux) {
	require := s.requireOperator

	mux.HandleFunc("GET /v1/admin/sessions/{id}/traces", require(s.handleAdminSessionTraces))
	mux.HandleFunc("GET /v1/admin/sessions/{id}", require(s.handleAdminSessionGet))
	mux.HandleFunc("GET /v1/admin/sessions", require(s.handleAdminSessionsList))

	mux.HandleFunc("GET /v1/admin/presences", require(func(w http.ResponseWriter, r *http.Request) {
		kind := r.URL.Query().Get("kind")
		if kind == "" {
			kind = catalog.KindReal
		}
		if kind == "all" {
			kind = ""
		}
		list, err := s.cat.ListPresences(r.Context(), kind)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if list == nil {
			list = []catalog.Presence{}
		}
		writeJSON(w, http.StatusOK, list)
	}))

	mux.HandleFunc("POST /v1/admin/presences", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Notes       string `json:"notes"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if !isValidSlug(req.Slug) || req.DisplayName == "" {
			writeError(w, http.StatusBadRequest, "slug and display_name are required")
			return
		}
		p := catalog.Presence{Slug: req.Slug, DisplayName: req.DisplayName, Notes: req.Notes, CreatedBy: operatorFrom(r).Email}
		if err := s.cat.InsertPresence(r.Context(), p); err != nil {
			if catalog.IsUniqueViolation(err) {
				writeError(w, http.StatusConflict, "slug already exists")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		created, err := s.cat.GetPresenceBySlug(r.Context(), req.Slug)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := scaffold.Memorome(s.memoromeRoot, req.Slug, req.DisplayName, s.templateVoids); err != nil {
			slog.Warn("scaffold memorome failed", "slug", req.Slug, "root", s.memoromeRoot, "err", err)
		}
		s.autoDeployLatest(r.Context(), created, operatorFrom(r).Email)
		s.audit(r.Context(), created.ID, operatorFrom(r).Email, "created", map[string]string{"slug": req.Slug})
		slog.Info("presence registered", "slug", req.Slug, "by", operatorFrom(r).Email)
		writeJSON(w, http.StatusCreated, created)
	}))

	mux.HandleFunc("GET /v1/admin/presences/{id}", require(func(w http.ResponseWriter, r *http.Request) {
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
		list, _ := s.cat.ListInvites(r.Context(), id)
		keys, _ := s.cat.ListNFCKeys(r.Context(), id)
		invites := make([]inviteView, 0, len(list))
		for _, inv := range list {
			invites = append(invites, s.inviteView(inv))
		}
		if keys == nil {
			keys = []catalog.NFCKey{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"presence": p, "invites": invites, "keys": keys,
		})
	}))

	mux.HandleFunc("PATCH /v1/admin/presences/{id}", require(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var req struct {
			DisplayName *string `json:"display_name"`
			Status      *string `json:"status"`
			Notes       *string `json:"notes"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		apply := func(err error) bool {
			if errors.Is(err, catalog.ErrNotFound) {
				writeError(w, http.StatusNotFound, "presence not found")
				return false
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return false
			}
			return true
		}
		if req.DisplayName != nil {
			if *req.DisplayName == "" {
				writeError(w, http.StatusBadRequest, "display_name cannot be empty")
				return
			}
			if !apply(s.cat.SetPresenceDisplayName(r.Context(), id, *req.DisplayName)) {
				return
			}
		}
		if req.Status != nil && !apply(s.cat.SetPresenceStatus(r.Context(), id, *req.Status)) {
			return
		}
		if req.Notes != nil && !apply(s.cat.SetPresenceNotes(r.Context(), id, *req.Notes)) {
			return
		}
		p, err := s.cat.GetPresence(r.Context(), id)
		if !apply(err) {
			return
		}
		s.audit(r.Context(), id, operatorFrom(r).Email, "updated", req)
		writeJSON(w, http.StatusOK, p)
	}))

	mux.HandleFunc("POST /v1/admin/presences/{id}/rename", require(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var req struct {
			Slug string `json:"slug"`
		}
		if err := decodeJSON(r, &req); err != nil || !isValidSlug(req.Slug) {
			writeError(w, http.StatusBadRequest, "a valid slug is required")
			return
		}
		p, err := s.cat.GetPresence(r.Context(), id)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if p.Slug == req.Slug {
			writeJSON(w, http.StatusOK, p)
			return
		}
		if _, err := s.cat.GetPresenceBySlug(r.Context(), req.Slug); err == nil {
			writeError(w, http.StatusConflict, "slug already exists")
			return
		}
		copied, err := copyMemorome(s.memoromeRoot, p.Slug, req.Slug)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if err := s.cat.SetPresenceSlug(r.Context(), id, req.Slug); err != nil {
			if copied {
				_ = os.RemoveAll(filepath.Join(s.memoromeRoot, req.Slug))
			}
			if catalog.IsUniqueViolation(err) {
				writeError(w, http.StatusConflict, "slug already exists")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		renamed, err := s.cat.GetPresence(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r.Context(), id, operatorFrom(r).Email, "renamed", map[string]string{"from": p.Slug, "to": req.Slug})
		slog.Info("presence renamed", "from", p.Slug, "to", req.Slug, "memorome_copied", copied, "by", operatorFrom(r).Email)
		writeJSON(w, http.StatusOK, renamed)
	}))

	mux.HandleFunc("POST /v1/admin/presences/{id}/activate", require(func(w http.ResponseWriter, r *http.Request) {
		err := s.cat.SetPresenceStatus(r.Context(), r.PathValue("id"), catalog.StatusActive)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r.Context(), r.PathValue("id"), operatorFrom(r).Email, "activated", nil)
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("DELETE /v1/admin/presences/{id}", require(func(w http.ResponseWriter, r *http.Request) {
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
		// Sessions live in kodama-api's SQLite; the platform only removes catalog
		// rows for presences that never went live.
		if p.Status == catalog.StatusActive {
			writeError(w, http.StatusConflict, "retire the presence before deleting it")
			return
		}
		if err := s.cat.DeletePresence(r.Context(), id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		slog.Info("presence deleted", "slug", p.Slug, "by", operatorFrom(r).Email)
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("GET /v1/admin/presences/{id}/invites", require(func(w http.ResponseWriter, r *http.Request) {
		list, err := s.cat.ListInvites(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		views := make([]inviteView, 0, len(list))
		for _, inv := range list {
			views = append(views, s.inviteView(inv))
		}
		writeJSON(w, http.StatusOK, views)
	}))

	mux.HandleFunc("POST /v1/admin/presences/{id}/invites", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Role       string `json:"role"`
			ListenerID string `json:"listener_id"`
		}
		_ = decodeJSON(r, &req)
		id := r.PathValue("id")
		if _, err := s.cat.GetPresence(r.Context(), id); err != nil {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		inv, err := s.cat.CreateListenerInvite(r.Context(), id, req.Role, req.ListenerID, operatorFrom(r).Email, inviteTTL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.audit(r.Context(), id, operatorFrom(r).Email, "invite_minted", map[string]string{"role": inv.Role, "invite_id": inv.ID, "listener_id": inv.ListenerID})
		writeJSON(w, http.StatusCreated, s.inviteView(inv))
	}))

	mux.HandleFunc("POST /v1/admin/invites/{id}/email", require(s.handleInviteEmail))

	mux.HandleFunc("POST /v1/admin/invites/{id}/revoke", require(func(w http.ResponseWriter, r *http.Request) {
		inv, err := s.cat.RevokeInvite(r.Context(), r.PathValue("id"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "invite not found or no longer pending")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r.Context(), inv.PresenceID, operatorFrom(r).Email, "invite_revoked", map[string]string{"role": inv.Role, "invite_id": inv.ID, "listener_id": inv.ListenerID})
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("GET /v1/admin/presences/{id}/listeners", require(func(w http.ResponseWriter, r *http.Request) {
		list, err := s.cat.ListListeners(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if list == nil {
			list = []catalog.Listener{}
		}
		writeJSON(w, http.StatusOK, list)
	}))

	mux.HandleFunc("POST /v1/admin/presences/{id}/listeners", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DisplayName  string `json:"display_name"`
			Relationship string `json:"relationship"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		id := r.PathValue("id")
		if _, err := s.cat.GetPresence(r.Context(), id); err != nil {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		l, err := s.cat.CreateListener(r.Context(), id, req.DisplayName, req.Relationship, operatorFrom(r).Email)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.audit(r.Context(), id, operatorFrom(r).Email, "listener_added", map[string]string{"listener_id": l.ID, "display_name": l.DisplayName})
		writeJSON(w, http.StatusCreated, l)
	}))

	mux.HandleFunc("POST /v1/admin/listeners/{id}/revoke", require(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.cat.GetListener(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, "listener not found")
			return
		}
		if err := s.cat.RevokeListener(r.Context(), l.ID); err != nil {
			writeError(w, http.StatusNotFound, "listener not found or already revoked")
			return
		}
		s.audit(r.Context(), l.PresenceID, operatorFrom(r).Email, "listener_revoked", map[string]string{"listener_id": l.ID})
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("GET /v1/admin/presences/{id}/passkeys", require(func(w http.ResponseWriter, r *http.Request) {
		keys, err := s.cat.ListPasskeys(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if keys == nil {
			keys = []catalog.Passkey{}
		}
		writeJSON(w, http.StatusOK, keys)
	}))

	mux.HandleFunc("POST /v1/admin/passkeys/{id}/revoke", require(func(w http.ResponseWriter, r *http.Request) {
		pk, err := s.cat.GetPasskey(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, "passkey not found")
			return
		}
		if err := s.cat.RevokePasskey(r.Context(), pk.ID); err != nil {
			writeError(w, http.StatusNotFound, "passkey not found or already revoked")
			return
		}
		s.audit(r.Context(), pk.PresenceID, operatorFrom(r).Email, "passkey_revoked", map[string]string{"passkey_id": pk.ID})
		w.WriteHeader(http.StatusNoContent)
	}))

	// An admin passkey opens every presence: its app shows the presence
	// picker after unlock instead of going straight to its own presence.
	mux.HandleFunc("POST /v1/admin/passkeys/{id}/admin", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Admin *bool `json:"admin"`
		}
		if err := decodeJSON(r, &req); err != nil || req.Admin == nil {
			writeError(w, http.StatusBadRequest, `body must be {"admin": true|false}`)
			return
		}
		pk, err := s.cat.SetPasskeyAdmin(r.Context(), r.PathValue("id"), *req.Admin)
		if err != nil {
			writeError(w, http.StatusNotFound, "passkey not found or revoked")
			return
		}
		action := "passkey_admin_off"
		if pk.Admin {
			action = "passkey_admin_on"
		}
		s.audit(r.Context(), pk.PresenceID, operatorFrom(r).Email, action, map[string]string{"passkey_id": pk.ID})
		writeJSON(w, http.StatusOK, pk)
	}))

	mux.HandleFunc("GET /v1/admin/presences/{id}/keys", require(func(w http.ResponseWriter, r *http.Request) {
		keys, err := s.cat.ListNFCKeys(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if keys == nil {
			keys = []catalog.NFCKey{}
		}
		writeJSON(w, http.StatusOK, keys)
	}))

	mux.HandleFunc("POST /v1/admin/presences/{id}/keys", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			UID      string `json:"uid"`
			PublicID string `json:"public_id"`
			Label    string `json:"label"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		key, err := s.cat.InsertNFCKey(r.Context(), req.UID, req.PublicID, r.PathValue("id"), req.Label)
		if err != nil {
			if catalog.IsUniqueViolation(err) {
				writeError(w, http.StatusConflict, "pad already bound")
				return
			}
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.audit(r.Context(), r.PathValue("id"), operatorFrom(r).Email, "nfc_registered", map[string]string{"key_id": key.ID, "label": key.Label})
		writeJSON(w, http.StatusCreated, key)
	}))

	mux.HandleFunc("POST /v1/admin/keys/{id}/revoke", require(func(w http.ResponseWriter, r *http.Request) {
		err := s.cat.RevokeNFCKey(r.Context(), r.PathValue("id"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "key not found or already revoked")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("PATCH /v1/admin/keys/{id}", require(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Label string `json:"label"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		err := s.cat.RelabelNFCKey(r.Context(), r.PathValue("id"), req.Label)
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "key not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("GET /v1/admin/presences/{id}/devices", require(s.handleListDevices))
	mux.HandleFunc("POST /v1/admin/devices/{id}/revoke", require(s.handleRevokeDevice))
	mux.HandleFunc("GET /v1/admin/presences/{id}/summary", require(s.handlePresenceSummary))
	mux.HandleFunc("GET /v1/admin/presences/{id}/activity", require(s.handlePresenceActivity))
	mux.HandleFunc("GET /v1/admin/presences/{id}/eval-stats", require(s.handlePresenceEvalStats))
	mux.HandleFunc("GET /v1/admin/presences/{id}/memorome/tree", require(s.handleMemoromeTree))
	mux.HandleFunc("GET /v1/admin/presences/{id}/memorome/file", require(s.handleMemoromeFile))
	mux.HandleFunc("GET /v1/admin/presences/{id}/memorome/media", require(s.handleMemoromeMedia))
	mux.HandleFunc("GET /v1/admin/presences/{id}/memorome/log", require(s.handleMemoromeLog))
	mux.HandleFunc("GET /v1/admin/presences/{id}/onboarding", require(s.handleOnboarding))
	mux.HandleFunc("GET /v1/admin/presences/{id}/onboarding/facts", require(s.handleOnboardingFacts))
	mux.HandleFunc("GET /v1/admin/presences/{id}/onboarding/visits", require(s.handleOnboardingVisits))
	mux.HandleFunc("GET /v1/admin/presences/{id}/onboarding/responses", require(s.handleOnboardingResponses))
	mux.HandleFunc("POST /v1/admin/presences/{id}/fixtures/{name}", require(s.handleApplyFixture))
	mux.HandleFunc("POST /v1/admin/presences/{id}/sessions/delete", require(s.handleDeleteSessions))

	mux.HandleFunc("GET /v1/admin/operators", require(func(w http.ResponseWriter, r *http.Request) {
		ops, err := s.cat.ListOperators(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if ops == nil {
			ops = []catalog.Operator{}
		}
		writeJSON(w, http.StatusOK, ops)
	}))
}

// inviteView is an invite with the link that enrolls a passkey for it.
// CanEmail says this environment can email that link.
type inviteView struct {
	catalog.Invite
	EnrollURL string `json:"enroll_url,omitempty"`
	CanEmail  bool   `json:"can_email"`
}

func (s *Server) inviteView(inv catalog.Invite) inviteView {
	base := s.cfg.Platform.ListenerAppURL
	if inv.Role == "donor" {
		base = s.cfg.Platform.DonorAppURL
	}
	if base == "" {
		return inviteView{Invite: inv}
	}
	return inviteView{Invite: inv, EnrollURL: enrollURL(base, inv.Code), CanEmail: s.mailer != nil}
}

// enrollURL is the family app's link that enrolls a passkey for an invite
// code. The iOS apps claim /l/* on their hosts, so on an iPhone with the
// app installed the link opens in the app; elsewhere it opens the web app.
// The web app still accepts the older /?enroll=<code> form.
func enrollURL(base, code string) string {
	return strings.TrimRight(base, "/") + "/l/enroll/" + url.PathEscape(code)
}
