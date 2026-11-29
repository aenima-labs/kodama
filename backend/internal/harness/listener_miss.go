package harness

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/memorome"
)

// A listener-mode reply that calls abstain files a listener_miss void in the
// listener's own folder (docs/14-memorome.md §5, OD-015). The abstain tool
// itself writes nothing: a speculative reply runs its tools and may be
// dropped, so the void is filed from the outcome of the reply the session
// kept, after the turn is stored.

// listenerMissSkip says why a session files no listener misses, or "" when it
// does. Only a session whose listener memory is kept files one: a named
// listener (an anonymous or eval listener's folder is never read again), a
// presence that remembers listeners across sessions (not listener_memory=
// session), a spoken session (text sessions are not compiled either), and not
// an evaluation run (memorizer_jobs=off keeps the memorome as it was).
func listenerMissSkip(sc tools.SessionContext, textMode, memorizerJobsOff bool) string {
	switch {
	case sc.Role != "listener":
		return "not a listener session"
	case sc.ListenerID == "" || sc.ListenerName == "":
		return "no named listener"
	case sc.SessionOnlyMemory:
		return "the presence keeps no listener memory"
	case textMode:
		return "text session"
	case memorizerJobsOff:
		return "memorizer jobs are off"
	case sc.MemoromePages == nil || sc.MemoromeRoot == "" || sc.PresenceSlug == "":
		return "no memorome"
	}
	return ""
}

// noteListenerMiss files the void for an abstained listener reply. A failure
// is logged: the reply has already been given.
func (vs *VoiceSession) noteListenerMiss(ctx context.Context, sc tools.SessionContext, turnText string, out TurnOutcome) {
	if !out.Abstained {
		return
	}
	vs.mu.Lock()
	jobsOff := vs.deps.MemorizerJobsOff
	vs.mu.Unlock()
	if skip := listenerMissSkip(sc, vs.textMode, jobsOff); skip != "" {
		slog.Debug("listener miss not filed", "session", vs.sessionID, "why", skip)
		return
	}
	path, err := recordListenerMiss(ctx, sc, turnText, out.AbstainReason, time.Now())
	if err != nil {
		slog.Warn("listener miss not filed", "session", vs.sessionID, "err", err)
		return
	}
	slog.Info("listener miss filed", "session", vs.sessionID, "path", path)
}

func recordListenerMiss(ctx context.Context, sc tools.SessionContext, turnText, reason string, when time.Time) (string, error) {
	return memorome.RecordListenerMiss(ctx, sc.MemoromePages, filepath.Join(sc.MemoromeRoot, sc.PresenceSlug), sc.PresenceID, memorome.ListenerMiss{
		ListenerID:   sc.ListenerID,
		ListenerName: sc.ListenerName,
		SessionID:    sc.SessionID,
		Question:     turnText,
		Reason:       reason,
		When:         when,
	})
}
