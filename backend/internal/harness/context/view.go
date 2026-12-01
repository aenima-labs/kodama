package promptctx

import (
	"context"
)

// Kind is which user message a turn materializes.
type Kind string

const (
	KindLive       Kind = "live"
	KindSpeakFirst Kind = "speak_first"
	KindIdleNudge  Kind = "idle_nudge"
	KindMediaNudge Kind = "media_nudge"
)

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
	// Contradiction is the open contradiction a donor session may raise.
	Contradiction ContradictionView
	Recall        RecallView
	// WithholdTools names tools removed from every model request of this
	// turn (a recall mode with the lookup tools off). Empty offers every tool.
	WithholdTools []string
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
	// ListenerName and ListenerRelationship name the listener when a
	// passkey signed them in.
	ListenerName         string
	ListenerRelationship string
}

// RecallPageView is one compiled memorome page recalled for this turn.
type RecallPageView struct {
	Path    string
	Excerpt string
}

// RecallView is the semantic slot before rendering. Pages are in rank order.
type RecallView struct {
	// Active is true when the presence recalls pages for the reply (recall
	// mode wait, background or both), whether or not a page was found.
	Active bool
	// NoSearch is true when the memorome lookup tools are withheld from the
	// model. The slot then tells the model to abstain when the recalled
	// pages do not answer, instead of telling it to search.
	NoSearch bool
	Pages    []RecallPageView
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

// ClaimView is one side of a contradiction: what the donor said.
type ClaimView struct {
	Said string
}

// ContradictionView is the open contradiction the interviewer may put to the
// donor (docs/14-memorome.md §5): two things they said that cannot both be
// true. Present is false when there is none, or while a form or the donor's
// own material is on screen.
type ContradictionView struct {
	Present  bool
	Path     string
	Title    string
	Question string
	Claims   []ClaimView
}

// Materialize carries a Turn across every model call of one agent run.
// Each call renders the role file and the briefing again. Neither string
// is stored on the ADK session.
type Materialize struct {
	turn Turn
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
