package harness

import (
	"log/slog"

	"github.com/nats-io/nats.go"
)

const turnSubjectPrefix = "sessions."

// TurnSubject is the NATS request-reply subject for HTTP eval turns.
func TurnSubject(sessionID string) string {
	return turnSubjectPrefix + sessionID + ".turn"
}

// StopSubject is published when an eval trial is purged so the worker can
// exit Run without waiting on LiveKit disconnect.
func StopSubject(sessionID string) string {
	return turnSubjectPrefix + sessionID + ".stop"
}

// WatchStop subscribes to StopSubject(sessionID) and calls cancel. The
// returned function unsubscribes. Nil nc, empty sessionID, or nil cancel
// is a no-op.
func WatchStop(nc *nats.Conn, sessionID string, cancel func()) func() {
	noop := func() {}
	if nc == nil || sessionID == "" || cancel == nil {
		return noop
	}
	sub, err := nc.Subscribe(StopSubject(sessionID), func(*nats.Msg) { cancel() })
	if err != nil {
		slog.Warn("subscribe session stop", "session_id", sessionID, "err", err)
		return noop
	}
	return func() { _ = sub.Unsubscribe() }
}
