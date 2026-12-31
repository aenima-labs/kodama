package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/google/uuid"
)

const (
	handoffTTL       = 5 * time.Minute
	handoffCodeLen   = 8
	deviceTokenBytes = 32
)

// crockford alphabet — unambiguous for reading a code off a QR or typing it.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func registerHandoffRoutes(mux *http.ServeMux, cfg *config.Config, db *data.DB) {
	mux.HandleFunc("POST /v1/handoff", func(w http.ResponseWriter, r *http.Request) {
		role := "donor"
		if r.ContentLength != 0 {
			var body struct {
				Role string `json:"role"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			if body.Role != "" {
				role = body.Role
			}
		}
		if role != "donor" && role != "listener" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		id := uuid.NewString()
		code, err := randomHandoffCode()
		if err != nil {
			slog.Error("handoff: mint code", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		expires := time.Now().Add(handoffTTL)
		if err := data.CreateHandoff(r.Context(), db, id, code, role, expires); err != nil {
			slog.Error("handoff: insert", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"id":         id,
			"code":       code,
			"expires_at": expires.Unix(),
		})
	})

	mux.HandleFunc("GET /v1/handoff/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		h, err := data.GetHandoff(r.Context(), db, id)
		if err != nil {
			if errors.Is(err, data.ErrNotFound) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if time.Now().After(h.ExpiresAt) && h.Status == data.HandoffPending {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"status": "expired"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if h.Status != data.HandoffCompleted || h.IssuedToken == "" {
			json.NewEncoder(w).Encode(map[string]any{"status": h.Status})
			return
		}
		token := h.IssuedToken
		if err := data.ConsumeHandoff(r.Context(), db, id); err != nil {
			slog.Error("handoff: consume", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"status": "completed",
			"token":  token,
			"role":   h.Role,
		})
	})

	mux.HandleFunc("POST /v1/handoff/{code}/complete", func(w http.ResponseWriter, r *http.Request) {
		approver, ok := approverRole(r, cfg)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
		h, err := data.GetHandoffByCode(r.Context(), db, code)
		if err != nil {
			if errors.Is(err, data.ErrNotFound) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if h.Status != data.HandoffPending {
			http.Error(w, "handoff already used", http.StatusConflict)
			return
		}
		if time.Now().After(h.ExpiresAt) {
			http.Error(w, "handoff expired", http.StatusGone)
			return
		}
		// A phone approves only a browser of its own role, so a donor token
		// cannot sign a listener in and the reverse.
		if approver != h.Role {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		raw, err := randomDeviceToken()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := mintHandoffToken(r.Context(), db, bearerToken(r), raw, h.Role); err != nil {
			slog.Error("handoff: mint device token", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := data.CompleteHandoff(r.Context(), db, h.ID, raw); err != nil {
			slog.Error("handoff: complete", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// mintHandoffToken stores the browser's token. It opens exactly what the
// approving phone's does: a phone signed in with its own device token passes
// on that token's presence, listener and passkey, and one that holds a
// deployment token passes on the role alone.
func mintHandoffToken(ctx context.Context, db *data.DB, approver, raw, role string) error {
	_, scoped, err := deviceScope(ctx, approver)
	if err != nil {
		return err
	}
	if scoped {
		return requestAuth.cat.CloneDeviceToken(ctx, approver, raw)
	}
	return data.InsertDeviceToken(ctx, db, uuid.NewString(), raw, role)
}

func randomHandoffCode() (string, error) {
	buf := make([]byte, handoffCodeLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, handoffCodeLen)
	for i, b := range buf {
		out[i] = crockford[int(b)%len(crockford)]
	}
	return string(out), nil
}

func randomDeviceToken() (string, error) {
	buf := make([]byte, deviceTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
