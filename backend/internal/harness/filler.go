package harness

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// fillerKind picks which phrases a filler may use.
type fillerKind int

const (
	// fillerThinking covers a reply that is simply taking a while.
	fillerThinking fillerKind = iota
	// fillerLookup covers a reply that went to the memorome.
	fillerLookup
)

// fillerPhrases are spoken while a reply is prepared. They are short, say
// nothing about the person, and are never saved as a turn or shown in the
// transcript. Rotated so the same phrase does not come twice in a row.
var fillerPhrases = map[fillerKind][]string{
	fillerThinking: {
		"Hmm.",
		"Mm, let me think.",
		"Let me think about that.",
	},
	fillerLookup: {
		"Let me look into that.",
		"I'd need to dig into this. Hold on.",
		"Give me a moment to check.",
	},
}

const (
	defaultFillerAfter = 1500 * time.Millisecond
	// fillerFollowUp is how long after one filler a second may come, when
	// the reply still has not started.
	fillerFollowUp = 5 * time.Second
	// maxFillersPerTurn bounds how much Kodama says before it answers.
	maxFillersPerTurn = 2
)

// fillerBank holds the session's filler phrases, synthesized once with the
// session's TTS voice so a filler plays with no TTS wait. A phrase whose
// synthesis failed or has not finished is skipped.
type fillerBank struct {
	mu    sync.Mutex
	gen   int
	clips map[fillerKind][][]byte
	next  map[fillerKind]int
}

func newFillerBank() *fillerBank {
	return &fillerBank{clips: map[fillerKind][][]byte{}, next: map[fillerKind]int{}}
}

// warm synthesizes every phrase with synth, replacing any earlier set (a
// settings swap changes the voice). Meant to run in its own goroutine.
func (b *fillerBank) warm(ctx context.Context, synth func(context.Context, string) ([]byte, error)) {
	b.mu.Lock()
	b.gen++
	gen := b.gen
	b.clips = map[fillerKind][][]byte{}
	b.mu.Unlock()
	for kind, phrases := range fillerPhrases {
		for _, phrase := range phrases {
			clip, err := synth(ctx, phrase)
			if err != nil || len(clip) == 0 {
				if ctx.Err() != nil {
					return
				}
				slog.Warn("filler synthesis failed", "phrase", phrase, "err", err)
				continue
			}
			b.mu.Lock()
			if b.gen != gen {
				b.mu.Unlock()
				return
			}
			b.clips[kind] = append(b.clips[kind], clip)
			b.mu.Unlock()
		}
	}
}

// take returns the next clip of kind, falling back to the other kind when
// none of this kind is ready. nil when the bank is empty.
func (b *fillerBank) take(kind fillerKind) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, k := range []fillerKind{kind, 1 - kind} {
		clips := b.clips[k]
		if len(clips) == 0 {
			continue
		}
		i := b.next[k] % len(clips)
		b.next[k] = i + 1
		return clips[i]
	}
	return nil
}

// fillerPlan covers one turn's wait for its reply. The first filler is due
// `after` past the end of the user's speech; if the reply still has not
// started fillerFollowUp later, a second one follows. A memorome lookup
// plays a lookup filler at once, unless one already played. stop is called
// right before the reply's first clip; no filler starts after it.
type fillerPlan struct {
	sp   *turnSpeaker
	bank *fillerBank

	mu      sync.Mutex
	stopped bool
	played  int
	lookup  bool
	timer   *time.Timer
}

func (vs *VoiceSession) fillersEnabled() bool {
	return vs.deps.Voice.Fillers && !vs.textMode && vs.fillers != nil && vs.clientQueuesTTS()
}

// replyReadyGrace is how long a turn whose reply was already prepared
// (an adopted speculation) waits before a filler. Only the reply gate and
// the first chunk's TTS are left, so a filler would land right on top of
// the answer; it plays only if those stall.
const replyReadyGrace = time.Second

// startFillers arms the plan for a turn whose speech ended at speechEnd.
// replyReady says the reply text already exists. It returns nil when fillers
// are off; every fillerPlan method accepts nil.
func (vs *VoiceSession) startFillers(sp *turnSpeaker, speechEnd time.Time, replyReady bool) *fillerPlan {
	if !vs.fillersEnabled() || sp == nil || !sp.queue {
		return nil
	}
	after := defaultFillerAfter
	if ms := vs.deps.Voice.FillerAfterMs; ms > 0 {
		after = time.Duration(ms) * time.Millisecond
	}
	due := speechEnd.Add(after)
	if notBefore := time.Now().Add(replyReadyGrace); replyReady && due.Before(notBefore) {
		due = notBefore
	}
	p := &fillerPlan{sp: sp, bank: vs.fillers}
	p.mu.Lock()
	p.schedule(time.Until(due), fillerThinking)
	p.mu.Unlock()
	return p
}

// schedule arms the next filler. Callers hold p.mu: an overdue filler fires
// at once, and fire reads p.timer.
func (p *fillerPlan) schedule(d time.Duration, kind fillerKind) {
	if d < 0 {
		d = 0
	}
	p.timer = time.AfterFunc(d, func() { p.fire(kind) })
}

// fire plays one filler unless the plan stopped or is spent. It holds p.mu
// across the send so stop cannot return while a filler is still going out
// ahead of the reply.
func (p *fillerPlan) fire(kind fillerKind) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || p.played >= maxFillersPerTurn {
		return
	}
	if kind == fillerLookup && p.lookup {
		return
	}
	clip := p.bank.take(kind)
	if clip == nil {
		return
	}
	if !p.sp.play(clip, "filler", false) {
		p.stopped = true
		return
	}
	p.played++
	if kind == fillerLookup {
		p.lookup = true
	}
	slog.Info("filler played", "session", p.sp.vs.sessionID, "kind", kind, "n", p.played)
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.played < maxFillersPerTurn {
		// Follow-up covers a wait that keeps going; it uses the lookup
		// phrases ("Give me a moment to check.") so it does not repeat a hum.
		p.schedule(fillerFollowUp, fillerLookup)
	}
}

// onTool plays a lookup filler as soon as the reply reaches for the
// memorome, the clearest sign a long wait is coming.
func (p *fillerPlan) onTool(name string) {
	if p == nil {
		return
	}
	switch name {
	case "memorome_search", "memorome_read", "memorome_list", "recall_listener":
	default:
		return
	}
	p.mu.Lock()
	done := p.stopped || p.lookup || p.played >= maxFillersPerTurn
	p.mu.Unlock()
	if !done {
		go p.fire(fillerLookup)
	}
}

// stop ends the plan. A filler already being sent finishes first.
func (p *fillerPlan) stop() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped = true
	if p.timer != nil {
		p.timer.Stop()
	}
	return p.played
}
