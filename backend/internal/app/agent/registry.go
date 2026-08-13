package agent

import (
	"log/slog"
	"sync"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness"
	kodamalivekit "github.com/aenimalabs/kodama/internal/livekit"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

// liveSession is one in-process voice session that can receive a mid-call
// settings hot-swap. audio may be nil if the Opus decoder failed to init
// (VAD disabled for that session).
type liveSession struct {
	vs      *harness.VoiceSession
	audio   *kodamalivekit.AudioSession
	vadBase kodamalivekit.VADConfig
}

// sessionRegistry tracks live VoiceSessions keyed by presence then session
// so a PUT /v1/presences/{slug}/settings can update every call currently
// using that profile (donor and listener inherit the same document).
type sessionRegistry struct {
	mu         sync.Mutex
	byPresence map[string]map[string]*liveSession // presenceID → sessionID → live
}

func newSessionRegistry() *sessionRegistry {
	return &sessionRegistry{byPresence: make(map[string]map[string]*liveSession)}
}

func (r *sessionRegistry) register(presenceID, sessionID string, ls *liveSession) {
	if r == nil || ls == nil || presenceID == "" || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.byPresence[presenceID]
	if m == nil {
		m = make(map[string]*liveSession)
		r.byPresence[presenceID] = m
	}
	m[sessionID] = ls
}

func (r *sessionRegistry) unregister(presenceID, sessionID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.byPresence[presenceID]
	if m == nil {
		return
	}
	delete(m, sessionID)
	if len(m) == 0 {
		delete(r.byPresence, presenceID)
	}
}

// sessions returns a snapshot of live sessions for presenceID. Unknown ids
// yield an empty slice, never nil-panic.
func (r *sessionRegistry) sessions(presenceID string) []*liveSession {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.byPresence[presenceID]
	out := make([]*liveSession, 0, len(m))
	for _, ls := range m {
		out = append(out, ls)
	}
	return out
}

// apply rebuilds STT/TTS/LLM clients and overlays VAD knobs on every live
// session for presenceID. Build failures are logged; the room is never
// cancelled and existing clients stay in place.
func (r *sessionRegistry) apply(cfg *config.Config, presenceID string, settings provider.ProfileSettings) {
	for _, ls := range r.sessions(presenceID) {
		if ls.vs == nil {
			continue
		}
		if err := ls.vs.ApplySettings(cfg, settings); err != nil {
			slog.Error("failed to apply live model settings",
				"presence_id", presenceID, "err", err)
			continue
		}
		if ls.audio != nil {
			ls.audio.UpdateVAD(settings.VAD.EndSilenceFrames, settings.VAD.SpeechThreshold, ls.vadBase)
		}
		slog.Info("applied live model settings", "presence_id", presenceID)
	}
}
