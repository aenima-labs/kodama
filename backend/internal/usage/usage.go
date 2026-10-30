// Package usage records one model call twice: as an OpenTelemetry metric
// (low-cardinality labels, scraped by Prometheus) and into a per-session
// accumulator that is flushed onto the session row.
package usage

import (
	"context"
	"strings"
	"sync"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

// Meta is the session the call belongs to. PresenceID is the label written
// on metrics: the source presence when Kind is eval, so clones do not each
// become a new series.
type Meta struct {
	PresenceID string
	Kind       string
	Component  string
	SessionID  string
}

// Event is one model call. Zero token counts are still recorded when the
// component is set, so STT and embedding calls show up.
type Event struct {
	Component    string
	Provider     string
	Model        string
	InputTokens  int64
	OutputTokens int64
	CachedTokens int64
	AudioSeconds float64
	Characters   int
	TTFTSeconds  float64
}

type accKey struct{}

// Accumulator sums events for one session.
type Accumulator struct {
	mu      sync.Mutex
	input   int64
	output  int64
	cached  int64
	speech  float64
	buckets []data.UsageBucket
}

// NewAccumulator starts an empty session total.
func NewAccumulator() *Accumulator { return &Accumulator{} }

// WithAccumulator returns a context that collects events for one session.
func WithAccumulator(ctx context.Context, acc *Accumulator) context.Context {
	return context.WithValue(ctx, accKey{}, acc)
}

// WithMeta attaches the presence the following calls are billed to.
func WithMeta(ctx context.Context, meta Meta) context.Context {
	return context.WithValue(ctx, metaKey{}, meta)
}

// WithComponent overrides the component label for this context only.
func WithComponent(ctx context.Context, component string) context.Context {
	meta := MetaFrom(ctx)
	meta.Component = component
	return WithMeta(ctx, meta)
}

type metaKey struct{}

// MetaFrom reads the meta attached to ctx.
func MetaFrom(ctx context.Context) Meta {
	meta, _ := ctx.Value(metaKey{}).(Meta)
	return meta
}

// Placement reports local or hosted from a provider or model name.
func Placement(provider, model string) string {
	s := strings.ToLower(provider + " " + model)
	switch {
	case strings.Contains(s, "local"), strings.Contains(s, "ollama"),
		strings.Contains(s, "piper"), strings.Contains(s, "whisper"):
		return "local"
	default:
		return "hosted"
	}
}

// Record adds the event to the session accumulator, when one is attached,
// and to the process metrics. Calls with no presence are ignored so unit
// tests do not create a series.
func Record(ctx context.Context, ev Event) {
	meta := MetaFrom(ctx)
	if meta.PresenceID == "" {
		return
	}
	if ev.Component == "" {
		ev.Component = meta.Component
	}
	if ev.Component == "" {
		ev.Component = "realtime"
	}
	kind := meta.Kind
	if kind == "" {
		kind = "real"
	}
	place := Placement(ev.Provider, ev.Model)
	if acc, ok := ctx.Value(accKey{}).(*Accumulator); ok && acc != nil {
		acc.add(ev, place)
	}
	telemetry.RecordModel(telemetry.ModelEvent{
		PresenceID:   meta.PresenceID,
		Kind:         kind,
		Component:    ev.Component,
		Provider:     ev.Provider,
		Model:        ev.Model,
		Placement:    place,
		InputTokens:  ev.InputTokens,
		OutputTokens: ev.OutputTokens,
		CachedTokens: ev.CachedTokens,
		AudioSeconds: ev.AudioSeconds,
		Characters:   ev.Characters,
		TTFTSeconds:  ev.TTFTSeconds,
	})
}

func (a *Accumulator) add(ev Event, place string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.input += ev.InputTokens
	a.output += ev.OutputTokens
	a.cached += ev.CachedTokens
	a.speech += ev.AudioSeconds
	b := data.UsageBucket{
		Component: ev.Component, Provider: ev.Provider, Model: ev.Model, Placement: place,
		InputTokens: ev.InputTokens, OutputTokens: ev.OutputTokens, CachedTokens: ev.CachedTokens,
		AudioSeconds: ev.AudioSeconds, Characters: ev.Characters,
	}
	a.buckets = append(a.buckets, b)
}

// Delta is the session totals collected so far.
func (a *Accumulator) Delta() data.UsageDelta {
	if a == nil {
		return data.UsageDelta{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	buckets := append([]data.UsageBucket(nil), a.buckets...)
	return data.UsageDelta{
		InputTokens: a.input, OutputTokens: a.output, CachedTokens: a.cached,
		SpeechSeconds: a.speech, Buckets: buckets,
	}
}

// Bind starts an accumulator on ctx. flush writes it through merge when the
// caller is done. merge may be nil.
func Bind(ctx context.Context, meta Meta) (context.Context, func(merge func(data.UsageDelta))) {
	acc := NewAccumulator()
	ctx = WithAccumulator(WithMeta(ctx, meta), acc)
	return ctx, func(merge func(data.UsageDelta)) {
		if merge == nil {
			return
		}
		merge(acc.Delta())
	}
}
