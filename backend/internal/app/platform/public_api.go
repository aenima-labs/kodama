package platform

import (
	"errors"
	"net/http"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// registerPublicRoutes wires the endpoints family devices call without an
// operator session.
//
//	POST /v1/invites/{code}/consume — trade an invite code for a device token
//	POST /v1/nfc/resolve            — {uid | public_id} → presence, bearer device token
func (s *Server) registerPublicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/invites/{code}/consume", func(w http.ResponseWriter, r *http.Request) {
		token, role, presenceID, err := s.cat.ConsumeInvite(r.Context(), r.PathValue("code"))
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "invite not found, expired, or already used")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		p, _ := s.cat.GetPresence(r.Context(), presenceID)
		writeJSON(w, http.StatusOK, map[string]string{
			"token": token, "role": role, "presence_id": presenceID, "presence_slug": p.Slug,
			"api_base_url": s.cfg.Platform.APIBaseURL,
		})
	})

	mux.HandleFunc("POST /v1/nfc/resolve", func(w http.ResponseWriter, r *http.Request) {
		raw := bearerToken(r)
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "device token required")
			return
		}
		dev, err := s.cat.LookupDeviceToken(r.Context(), raw)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unknown device token")
			return
		}
		var req struct {
			UID      string `json:"uid"`
			PublicID string `json:"public_id"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		var key catalog.NFCKey
		switch {
		case req.PublicID != "":
			key, err = s.cat.GetNFCKeyByPublicID(r.Context(), req.PublicID)
		case req.UID != "":
			key, err = s.cat.GetNFCKeyByUID(r.Context(), req.UID)
		default:
			writeError(w, http.StatusBadRequest, "uid or public_id required")
			return
		}
		if errors.Is(err, catalog.ErrNotFound) || (err == nil && key.RevokedAt != nil) {
			writeError(w, http.StatusNotFound, "pad not bound")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if dev.PresenceID != "" && dev.PresenceID != key.PresenceID {
			writeError(w, http.StatusForbidden, "pad belongs to another presence")
			return
		}
		p, err := s.cat.GetPresence(r.Context(), key.PresenceID)
		if err != nil {
			writeError(w, http.StatusNotFound, "presence not found")
			return
		}
		_ = s.cat.TouchNFCKey(r.Context(), key.ID)
		writeJSON(w, http.StatusOK, map[string]string{
			"presence_id": p.ID, "presence_slug": p.Slug, "display_name": p.DisplayName,
			"role": dev.Role, "api_base_url": s.cfg.Platform.APIBaseURL,
		})
	})
}
