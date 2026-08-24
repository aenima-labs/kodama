package agent

import (
	"sync"
	"time"
)

// participantDisconnectGrace is how long the agent stays in an empty room
// after the donor/listener participant leaves, so a transient drop (phone
// call, ICE blip) can reconnect to the same VoiceSession instead of
// tearing down in-memory conversation history.
const participantDisconnectGrace = 90 * time.Second

// participantGrace delays cancel until [delay] after the last
// onDisconnected, and aborts the pending cancel if onConnected fires first.
type participantGrace struct {
	mu     sync.Mutex
	timer  *time.Timer
	cancel func()
	delay  time.Duration
}

func newParticipantGrace(cancel func(), delay time.Duration) *participantGrace {
	return &participantGrace{cancel: cancel, delay: delay}
}

func (g *participantGrace) onDisconnected() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		g.timer.Stop()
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
