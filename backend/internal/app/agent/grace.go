package agent

import (
	"sync"
	"time"

	"github.com/livekit/protocol/livekit"
)

// participantDisconnectGrace is how long the agent stays in an empty room
// after the donor/listener participant is lost, so a transient drop (phone
// call, ICE blip) can reconnect to the same VoiceSession instead of
// tearing down in-memory conversation history.
const participantDisconnectGrace = 90 * time.Second

// participantGrace ends the session for a participant that disconnected. One
// that left on purpose ends it at once. Otherwise it delays cancel until
// [delay] after the last onDisconnected, and aborts the pending cancel if
// onConnected fires first.
type participantGrace struct {
	mu     sync.Mutex
	timer  *time.Timer
	cancel func()
	delay  time.Duration
}

func newParticipantGrace(cancel func(), delay time.Duration) *participantGrace {
	return &participantGrace{cancel: cancel, delay: delay}
}

// leftOnPurpose reports whether the participant's app closed the room itself
// (hang-up, lock, sign-out), so it will not come back to this session. The
// LiveKit server reports CLIENT_INITIATED only when the client sent a leave.
// A closed tab, a killed app or a lost network is CONNECTION_TIMEOUT, and the
// SDK's own full reconnect is DUPLICATE_IDENTITY; both can be followed by a
// rejoin, as can every other reason.
func leftOnPurpose(reason livekit.DisconnectReason) bool {
	return reason == livekit.DisconnectReason_CLIENT_INITIATED
}

// onDisconnected cancels the session now if reason says the participant left on
// purpose, and otherwise starts (or restarts) the grace period.
func (g *participantGrace) onDisconnected(reason livekit.DisconnectReason) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		g.timer.Stop()
		g.timer = nil
	}
	if leftOnPurpose(reason) {
		g.cancel()
		return
	}
	g.timer = time.AfterFunc(g.delay, g.cancel)
}

func (g *participantGrace) onConnected() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		g.timer.Stop()
		g.timer = nil
	}
}

func (g *participantGrace) stop() {
	g.onConnected()
}
