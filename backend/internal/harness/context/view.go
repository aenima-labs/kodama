package promptctx

import (
	"context"
	"sync"
)

// Kind is which user message a turn materializes.
type Kind string

const (
	KindLive       Kind = "live"
	KindSpeakFirst Kind = "speak_first"
	KindIdleNudge  Kind = "idle_nudge"
	KindMediaNudge Kind = "media_nudge"
)

// SourceRow records one working-memory read: which slot and field, where the
// text came from, and how it was cut. Note is a skip reason, a missing page,
// or the donor display name.
type SourceRow struct {
	Slot   string `json:"slot"`
	Field  string `json:"field"`
	Source string `json:"source,omitempty"`
	Chars  int    `json:"chars,omitempty"`
	Kept   int    `json:"kept,omitempty"`
	Cap    int    `json:"cap,omitempty"`
	Note   string `json:"note,omitempty"`
	// Text is the kept string for a page or recap. The desk shows it when the row is opened.
	Text string `json:"text,omitempty"`
}

// Turn is the structured input for one conversational model call.
// Prompt sentences are rendered from this value when the request is first
// written. Callers do not carry those sentences.
type Turn struct {
	Kind       Kind
	Role       string
	UserText   string
	System     SystemSource
	Brief      BriefView
	Onboarding OnboardingView
	// Sources is the construction record copied onto the composed span.
	// It is omitted from the assemble span JSON.
	Sources []SourceRow `json:"-"`
}

// SystemSource is the presence role file loaded at session start.
// The body is unexported so harness code cannot treat it as a prompt string
// it concatenates. Text is the copy written onto SystemInstruction once.
type SystemSource struct {
	body string
}

// NewSystemSource stores the role-file body for the first system-instruction write.
func NewSystemSource(body string) SystemSource {
	return SystemSource{body: body}
}

// Text returns the loaded role file. Call it only when writing SystemInstruction.
func (s SystemSource) Text() string { return s.body }

// Empty reports that no role file was loaded.
func (s SystemSource) Empty() bool { return s.body == "" }

// BriefView is the session-brief slot before rendering.
type BriefView struct {
	Present       bool
	Donor         bool
	DonorName     string
	Identity      string
	Current       string
	LifeOverview  string
	KodamaCurrent string
	Recap         string
	HasListener   bool
}

// FactView is one known profile fact, already sorted by the collector.
type FactView struct {
	Key   string
	Value string
}

// OnRequestView is one digression the donor may ask about.
type OnRequestView struct {
	ID   string
	Goal string
}

// NextItemView is the next unanswered form item, when one exists.
type NextItemView struct {
	ItemID       string
	Text         string
	Instruction  string
	ResponseType string
	HasScale     bool
	ScaleMin     int
	ScaleMax     int
	ScaleLabels  []string
}

// OnboardingView is the control slot before rendering.
type OnboardingView struct {
	HasFrontier         bool
	AlreadyCovered      bool
	NodeID              string
	Type                string
	Bank                string
	Ref                 string
	Goal                string
	Records             []string
	MustCover           []string
	Skippable           bool
	SimpleSuccessFact   string
	OnRequest           []OnRequestView
	ClientFocusActive   bool
	ClientFocusKind     string
	ClientFocusText     string
	ClientFocusAnalysis string
	NextItem            *NextItemView
	Known               []FactView
}

// Materialize carries a Turn across the before-model callbacks of one
// agent run. The first callback chain writes the rendered text into the
// request and seals. Later model calls in that run leave the request as written.
type Materialize struct {
	mu             sync.Mutex
	turn           Turn
	sealed         bool
	historyDropped int
}

// NewMaterialize binds a collected turn to one agent run.
func NewMaterialize(turn Turn) *Materialize {
	return &Materialize{turn: turn}
}

// Turn returns the collected views.
func (m *Materialize) Turn() Turn {
	if m == nil {
		return Turn{}
	}
	return m.turn
}

// Sealed reports that this run already wrote its prompt text into a request.
func (m *Materialize) Sealed() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sealed
}

// Seal marks the run so a later model call does not render again.
func (m *Materialize) Seal() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.sealed = true
	m.mu.Unlock()
}

// SetHistoryDropped records how many oldest history contents trim removed
// on this run. The composed span reads it when it seals.
func (m *Materialize) SetHistoryDropped(n int) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.historyDropped = n
	m.mu.Unlock()
}

// HistoryDropped returns the count stored by SetHistoryDropped.
func (m *Materialize) HistoryDropped() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.historyDropped
}

type materializeKey struct{}

// WithMaterialize attaches the turn for the before-model callbacks.
func WithMaterialize(ctx context.Context, m *Materialize) context.Context {
	if ctx == nil || m == nil {
		return ctx
	}
	return context.WithValue(ctx, materializeKey{}, m)
}

// MaterializeFrom returns the turn attached by WithMaterialize.
func MaterializeFrom(ctx context.Context) *Materialize {
	if ctx == nil {
		return nil
	}
	m, _ := ctx.Value(materializeKey{}).(*Materialize)
	return m
}
