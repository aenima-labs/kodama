package harness

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/model/provider"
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

// fillerStyle is how one filler level (provider.FillerSettings.Level) fills
// the wait for a reply. Times are measured from the end of the listener's
// speech (after) and from the end of the previous filler's playback
// (followUp, minGap), so a long phrase does not run into the next one.
type fillerStyle struct {
	// after is when the first filler is due.
	after time.Duration
	// followUp is the quiet after one filler before the next, while the
	// reply still has not started. 0 means no follow-up.
	followUp time.Duration
	// minGap is the least quiet between two fillers. A memorome lookup that
	// starts right after "Hmm." waits this long, so the two phrases are not
	// said back to back with the rest of the wait left silent.
	minGap time.Duration
	// max bounds how many fillers one turn gets.
	max int
}

// fillerStyleFor resolves a presence's filler settings. configuredAfterMs is
// config voice.filler_after_ms, the normal level's wait. ok is false when
// the presence turned fillers off.
//
//	light   one filler, after 2.5 s
//	normal  up to two, the first after 1.5 s, the next 4 s after it ends
//	heavy   up to three, the first after 1 s, then every 3 s
func fillerStyleFor(set provider.FillerSettings, configuredAfterMs int) (style fillerStyle, ok bool) {
	switch set.Level {
	case provider.FillerLevelOff:
		return fillerStyle{}, false
	case provider.FillerLevelLight:
		style = fillerStyle{after: 2500 * time.Millisecond, minGap: 2 * time.Second, max: 1}
	case provider.FillerLevelHeavy:
		style = fillerStyle{after: time.Second, followUp: 3 * time.Second, minGap: 1500 * time.Millisecond, max: 3}
	default: // "", normal, or a level this build does not know
		afterMs := provider.DefaultFillerAfterMs
		if configuredAfterMs > 0 {
			afterMs = configuredAfterMs
		}
		style = fillerStyle{after: time.Duration(afterMs) * time.Millisecond, followUp: 4 * time.Second, minGap: 2 * time.Second, max: 2}
	}
	if set.AfterMs > 0 {
		style.after = time.Duration(set.AfterMs) * time.Millisecond
	}
	return style, true
}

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
// style.after past the end of the user's speech; while the reply still has
// not started, another follows style.followUp after one ends, up to
// style.max. A memorome lookup makes the next filler a lookup phrase
// (onTool). stop is called right before the reply's first clip; no filler
// starts after it.
type fillerPlan struct {
	sp    *turnSpeaker
	bank  *fillerBank
	style fillerStyle

	mu       sync.Mutex
	stopped  bool
	played   int
	lookup   bool
	firstDue time.Time
	lastEnd  time.Time // when the last filler finishes playing
	timer    *time.Timer
	due      time.Time // when timer fires
	dueKind  fillerKind
	gen      int // bumped by every schedule, so a replaced timer does nothing

	// readyNow, when set, reports that the reply text already exists. The
	// first filler then waits replyReadyGrace once more (held), since the
	// answer is about to start. Set for plans armed before dispatch.
	readyNow func() bool
	held     bool
}

func (vs *VoiceSession) fillersEnabled() bool {
	if !vs.deps.Voice.Fillers || vs.textMode || vs.fillers == nil || !vs.clientQueuesTTS() {
		return false
	}
	_, on := vs.fillerStyle()
	return on
}

// fillerStyle is the session's filler level as its presence settings say
// now (ApplySettings may change it mid-session).
func (vs *VoiceSession) fillerStyle() (fillerStyle, bool) {
	vs.mu.Lock()
	set := vs.deps.Fillers
	vs.mu.Unlock()
	return fillerStyleFor(set, vs.deps.Voice.FillerAfterMs)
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
	style, _ := vs.fillerStyle()
	return vs.startFillersStyled(sp, speechEnd, replyReady, style)
}

func (vs *VoiceSession) startFillersStyled(sp *turnSpeaker, speechEnd time.Time, replyReady bool, style fillerStyle) *fillerPlan {
	if style.max < 1 {
		return nil
	}
	p := &fillerPlan{sp: sp, bank: vs.fillers, style: style, firstDue: speechEnd.Add(style.after)}
	p.mu.Lock()
	defer p.mu.Unlock()
	// Hold for a ready reply in the same lock: an overdue filler fires at
	// once, and could play before a later replyReady call held it back.
	at := p.firstDue
	if replyReady {
		p.held = true
		if notBefore := time.Now().Add(replyReadyGrace); at.Before(notBefore) {
			at = notBefore
		}
	}
	p.scheduleLocked(at, fillerThinking)
	return p
}

// replyReady holds a filler that has not played yet back for
// replyReadyGrace: the reply text exists, so the answer is about to start.
func (p *fillerPlan) replyReady() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.held = true
	if p.stopped || p.played > 0 || p.timer == nil {
		return
	}
	if notBefore := time.Now().Add(replyReadyGrace); p.due.Before(notBefore) {
		p.scheduleLocked(notBefore, p.dueKind)
	}
}

// holdWhileReady sets readyNow (see fillerPlan).
func (p *fillerPlan) holdWhileReady(ready func() bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.readyNow = ready
}

// scheduleLocked replaces the pending filler with one of kind at at. An
// overdue one fires at once. Callers hold p.mu.
func (p *fillerPlan) scheduleLocked(at time.Time, kind fillerKind) {
	if p.timer != nil {
		p.timer.Stop()
	}
	p.gen++
	gen := p.gen
	p.due, p.dueKind = at, kind
	d := time.Until(at)
	if d < 0 {
		d = 0
	}
	p.timer = time.AfterFunc(d, func() { p.fire(gen, kind) })
}

// fire plays one filler unless the plan stopped, is spent, or was
// rescheduled since gen. It holds p.mu across the send so stop cannot
// return while a filler is still going out ahead of the reply.
func (p *fillerPlan) fire(gen int, kind fillerKind) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen || p.stopped || p.played >= p.style.max {
		return
	}
	if p.played == 0 && !p.held && p.readyNow != nil && p.readyNow() {
		p.held = true
		p.scheduleLocked(time.Now().Add(replyReadyGrace), kind)
		return
	}
	p.timer = nil
	clip := p.bank.take(kind)
	if clip == nil {
		return
	}
	if !p.sp.play(clip, "filler", false) {
		p.stopped = true
		return
	}
	p.played++
	p.lastEnd = p.sp.playbackEnd()
	if kind == fillerLookup {
		p.lookup = true
	}
	slog.Info("filler played", "session", p.sp.vs.sessionID, "kind", kind, "n", p.played)
	if p.played < p.style.max && p.style.followUp > 0 {
		// A follow-up uses the lookup phrases ("Give me a moment to
		// check.") so it does not repeat a hum.
		p.scheduleLocked(p.lastEnd.Add(p.style.followUp), fillerLookup)
	}
}

// onTool makes the next filler a lookup phrase when the reply reaches for
// the memorome, the clearest sign a long wait is coming. Before any filler
// has played, the first one becomes the lookup phrase at its usual time.
// After one has, the lookup phrase comes style.minGap after it ends, in
// place of the later follow-up.
func (p *fillerPlan) onTool(name string) {
	if p == nil {
		return
	}
	switch name {
	case "memorome_search", "memorome_read", "memorome_list", memoromeNeighborsTool, "recall_listener":
	default:
		return
	}
	// Off the tool callback: a filler being sent holds p.mu.
	go p.lookupNext()
}

func (p *fillerPlan) lookupNext() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped || p.lookup || p.played >= p.style.max {
		return
	}
	at := p.due
	if p.played > 0 {
		at = p.lastEnd.Add(p.style.minGap)
	}
	if p.timer == nil && p.played == 0 {
		at = p.firstDue
	}
	p.scheduleLocked(at, fillerLookup)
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
	p.gen++
	return p.played
}

// earlyFillers is a filler plan armed before the gates decide (processTurn),
// for a chunk that will almost certainly get a reply. respondToTurn takes it
// over when it dispatches exactly that text; otherwise it is dropped when
// processTurn returns. Only the session loop touches it.
type earlyFillers struct {
	text string
	sp   *turnSpeaker
	plan *fillerPlan
}

// armEarlyFillers starts the fillers for text now, while the gates run.
func (vs *VoiceSession) armEarlyFillers(ctx context.Context, text string, speechEnd time.Time) {
	vs.dropEarlyFillers()
	if !vs.fillersEnabled() {
		return
	}
	sp := vs.newTurnSpeaker(ctx)
	plan := vs.startFillers(sp, speechEnd, false)
	if plan == nil {
		sp.close()
		return
	}
	// The speculation already running for this text tells the plan when
	// the reply is written, and when it reaches for the memorome.
	if s := vs.speculationFor(text); s != nil {
		plan.holdWhileReady(func() bool { return s.isDone() && s.err == nil })
		s.watch(plan.onTool)
	}
	vs.early = &earlyFillers{text: text, sp: sp, plan: plan}
}

// takeEarlyFillers hands the early speaker and plan to the turn that
// dispatches text. Both are nil when there is none for exactly that text.
func (vs *VoiceSession) takeEarlyFillers(text string) (*turnSpeaker, *fillerPlan) {
	e := vs.early
	vs.early = nil
	if e == nil {
		return nil, nil
	}
	if e.text != text {
		e.plan.stop()
		e.sp.close()
		return nil, nil
	}
	return e.sp, e.plan
}

// dropEarlyFillers ends an early plan no turn took: the gates held the chunk
// back, or the user went on talking.
func (vs *VoiceSession) dropEarlyFillers() {
	if e := vs.early; e != nil {
		vs.early = nil
		e.plan.stop()
		e.sp.close()
	}
}
