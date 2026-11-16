package harness

import (
	"context"
	"sync"
)

// addressGate is which "is this for Kodama?" classifier a chunk goes through.
type addressGate int

const (
	// addressGateNone: donors outside the self-portrait form are always
	// addressed.
	addressGateNone addressGate = iota
	// addressGateQuestionnaire: donor speech while a form is on screen;
	// biased toward staying quiet.
	addressGateQuestionnaire
	// addressGateListener: listeners ignore room chatter.
	addressGateListener
)

func (vs *VoiceSession) addressGateFor(ctx context.Context) addressGate {
	if vs.role != "donor" {
		return addressGateListener
	}
	if vs.shouldHoldQuestionnaireSilence(ctx) {
		return addressGateQuestionnaire
	}
	return addressGateNone
}

// turnGates is what the addressing and end-of-turn classifiers said about
// one chunk. A superseded gate was cut short because the user started
// speaking again; its other fields mean nothing.
type turnGates struct {
	wantsReply     bool // addressGateQuestionnaire
	addressed      bool // addressGateListener
	addrErr        error
	addrSuperseded bool

	complete      bool
	eotErr        error
	eotSuperseded bool
}

// addressPasses reports whether the chunk goes on toward a reply, given the
// address gate's verdict alone.
func (g turnGates) addressPasses(addr addressGate, text string) bool {
	switch addr {
	case addressGateQuestionnaire:
		return !g.addrSuperseded && g.addrErr == nil && (g.wantsReply || directQuestion(text))
	case addressGateListener:
		return g.addrSuperseded || (g.addrErr == nil && g.addressed)
	default:
		return true
	}
}

// runTurnGates runs the address gate on this chunk's text and, when
// needEOT, the end-of-turn gate on the whole pending turnText.
//
// Sequentially (the default), the end-of-turn call runs only after the
// address gate passes, each under its own speech-cancel watch. With
// VoiceConfig.ParallelGates both run at once under one watch: a classifier
// round trip comes off every dispatched turn, at the price of an
// end-of-turn call on speech that turns out not to be addressed. One watch,
// because SpeechStartCh carries one coalesced signal: two watchers would
// race for it and one would miss it.
//
// afterAddr, when set, gets the address verdict as soon as it is in, while
// the end-of-turn gate may still run. It is called on the caller's
// goroutine, and not when there is no address gate.
func (vs *VoiceSession) runTurnGates(ctx context.Context, text, turnText string, addr addressGate, needEOT bool, afterAddr func(turnGates)) turnGates {
	var g turnGates
	runAddr := func(ctx context.Context) {
		switch addr {
		case addressGateQuestionnaire:
			g.wantsReply, g.addrErr = vs.questionnaireSpeechWantsReply(ctx, text)
		case addressGateListener:
			g.addressed, g.addrErr = vs.isAddressed(ctx, text)
		}
		if afterAddr != nil {
			// The address verdict alone: copying all of g raced with the
			// end-of-turn goroutine still writing g.complete (go test -race).
			afterAddr(turnGates{wantsReply: g.wantsReply, addressed: g.addressed, addrErr: g.addrErr})
		}
	}

	if !vs.deps.Voice.ParallelGates {
		if addr != addressGateNone {
			addrCtx, check := vs.withSpeechCancel(ctx)
			runAddr(addrCtx)
			g.addrSuperseded = check()
		}
		if needEOT && g.addressPasses(addr, text) {
			eotCtx, check := vs.withSpeechCancel(ctx)
			g.complete, g.eotErr = vs.isTurnComplete(eotCtx, turnText)
			g.eotSuperseded = check()
		}
		return g
	}

	gateCtx, check := vs.withSpeechCancel(ctx)
	var wg sync.WaitGroup
	if needEOT {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.complete, g.eotErr = vs.isTurnComplete(gateCtx, turnText)
		}()
	}
	if addr != addressGateNone {
		runAddr(gateCtx)
	}
	wg.Wait()
	superseded := check()
	g.addrSuperseded, g.eotSuperseded = superseded, superseded
	return g
}
