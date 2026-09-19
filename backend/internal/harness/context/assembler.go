// Package promptctx implements the harness's context assembler: a small,
// budgeted merge of independent "contributions" into the working-memory
// document prepended to an agent turn. It exists so the session brief
// (backend/internal/harness/brief.go) and the donor onboarding graph's
// per-turn state (see backend/internal/onboarding) are two instances of one
// interface, rather than each hand-rolling its own injection point — and so
// future contributions (typed recall, listener topics, guardrail; see
// docs/12-cognition.md) slot in without a bespoke design each time.
//
// Named promptctx, not context, specifically so it never shadows the
// standard library's context package in call sites that need both.
package promptctx

import (
	"context"
	"strings"

	"gopkg.in/yaml.v3"
)

// Slot is a named working-memory section. The assembler groups rendered
// contributions by slot and emits them as a YAML document so the model
// (and later recall kinds) can address sections independently. Operational
// slots (control) outrank optional richness (brief, recall) via Reserved().
type Slot string

const (
	SlotControl  Slot = "control"
	SlotBrief    Slot = "brief"
	SlotNow      Slot = "now"
	SlotEpisodic Slot = "episodic"
	SlotSemantic Slot = "semantic"
	SlotImplied  Slot = "implied"
	SlotTopics   Slot = "topics"
)

// WorkingMemorySentinel is the first line of an assembled working-memory
// document. The BeforeModelCallback uses it to recognise (and replace)
// a previously injected block so assemblies never accumulate in a request.
const WorkingMemorySentinel = "# kodama-working-memory"

// Request is the per-turn input to Assemble / Contribution.Render.
// Today's brief and onboarding contributions only need Role, DonorName,
// and DeliveredNodeID; TurnText and ids are for future recall kinds that
// must be conversation-conditioned. An empty TurnText is session start
// (speak-first) or an idle nudge.
type Request struct {
	Role            string
	TurnText        string
	ConversationID  string
	PresenceID      string
	ListenerID      string
	TurnSeq         int
	DonorName       string
	DeliveredNodeID string

	// ClientFocusActive is true while the donor's client reports they are
	// looking at a specific self-portrait questionnaire item on screen
	// (rather than talking to the agent about it) — see
	// backend/internal/livekit.ClientFocus. Consumed by onboardingContribution
	// so the agent doesn't compete with on-screen progress by proactively
	// raising a new topic, and knows exactly what's in front of the donor
	// if they do speak.
	ClientFocusActive bool
	// ClientFocusText is the exact question text the donor is currently
	// looking at, when ClientFocusActive is true.
	ClientFocusText string
}

// Contribution is one independent, budgeted block of text a background
// process or deterministic reader wants injected into the next agent turn.
// Implementations must be cheap and non-blocking on the model itself —
// BuildSessionBrief's doc comment ("this is intentionally NOT an LLM call")
// is the standard every Contribution should meet; an Assembler has no
// timeout of its own and a slow Contribution stalls every turn.
type Contribution interface {
	// Name identifies the contribution for logging; not shown to the model.
	Name() string
	// Slot is the working-memory section this contribution fills.
	Slot() Slot
	// Priority ranks contributions when the total budget is tight — higher
	// runs first and gets first claim on the remaining (non-reserved) pool.
	// Ties are broken by the order passed to Assemble.
	Priority() int
	// Reserved is the minimum number of characters this contribution should
	// be guaranteed before any contribution gets a share of the leftover
	// pool — see Assemble. Return 0 for a contribution that is pure
	// "richness" (e.g. an optional compiled-page excerpt) with no operational floor.
	// This exists because, without it, a high-priority contribution that
	// happens to have a lot of optional prose (the session brief's compiled-page
	// excerpt) can consume the entire budget and leave a lower-priority but
	// operationally load-bearing contribution (the onboarding state block,
	// whose node_id/fact keys the model's tool calls depend on) with
	// nothing at all — see context_contributions.go's worklog note on this
	// exact failure mode.
	Reserved() int
	// Render returns this contribution's text, truncated to fit within
	// budget characters (0 or negative means "do not render at all" —
	// implementations should return "" rather than ignoring it). Returning
	// ("", nil) is normal (e.g. "no prior session," "not in donation mode")
	// and must not be treated as an error by the caller. Render should
	// place any content that is critical to correct tool use (ids, fact
	// keys) before optional prose, since budget — and therefore
	// TruncateExcerpt's cut point — is never guaranteed to cover
	// everything: truncation always cuts from the end.
	Render(ctx context.Context, req Request, budget int) (string, error)
}

// SourceRef is a memorome page a contribution read. Path plus content hash;
// the rendered excerpt is not stored.
type SourceRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// ContributionRecord is the durable assembler snapshot for one contribution.
// It has no rendered text.
type ContributionRecord struct {
	Name      string      `json:"name"`
	Slot      string      `json:"slot"`
	Priority  int         `json:"priority"`
	Reserved  int         `json:"reserved"`
	Budget    int         `json:"budget"`
	Used      int         `json:"used"`
	Truncated bool        `json:"truncated"`
	Sources   []SourceRef `json:"sources,omitempty"`
}

// AssembleSnapshot is document length plus per-contribution records.
type AssembleSnapshot struct {
	DocumentChars int                  `json:"document_chars"`
	Contributions []ContributionRecord `json:"contributions"`
	TraceID       string               `json:"-"`
	SpanID        string               `json:"-"`
}

// SourceReporter is an optional Contribution that reports memorome pages it read.
type SourceReporter interface {
	Sources() []SourceRef
}

// Assembler merges Contributions under a total character budget.
type Assembler struct {
	// Budget is the total character budget across all contributions in one
	// Assemble call. Kept deliberately small — this is prompt overhead
	// paid on every turn it's used for, not a place to dump arbitrary
	// context (see the per-contribution budget notes in brief.go for the
	// numbers this was tuned against). The YAML envelope around slots is
	// not charged against this number (it is a few dozen characters).
	Budget int
}

// Assemble renders contributions in descending Priority order (stable for
// equal priorities), groups non-empty results by Slot, and returns a YAML
// working-memory document (or "" if nothing rendered) plus contribution
// records without rendered text.
//
// Budget allocation is two-pass so a contribution's Reserved() floor is
// never starved by another contribution's optional richness, regardless of
// priority order:
//
//  1. Reservation pass: each contribution's min(Reserved(), remaining) is
//     set aside from the total budget, in priority order (so if the total
//     budget can't cover every floor, higher-priority contributions still
//     get their reservation first).
//  2. Render pass: each contribution is rendered in priority order with its
//     own reservation plus an equal share of whatever's left in the shared
//     pool after every reservation was set aside — so a contribution that
//     renders shorter than its reserved floor frees that space back into
//     the pool for the contributions rendered after it (see the running
//     "unclaimedPool" adjustment below).
//
// Errors from an individual Contribution are logged by the caller's
// discretion — Assemble itself skips a failing contribution and continues
// with the others, since one contribution failing (e.g. a store read timing
// out) should never take down the whole turn.
func (a Assembler) Assemble(ctx context.Context, req Request, contributions ...Contribution) (string, []ContributionRecord, []error) {
	ordered := make([]Contribution, len(contributions))
	copy(ordered, contributions)
	stableSortByPriorityDesc(ordered)

	reserved := make([]int, len(ordered))
	sharedPool := a.Budget
	for i, c := range ordered {
		r := c.Reserved()
		if r < 0 {
			r = 0
		}
		if r > sharedPool {
			r = sharedPool
		}
		reserved[i] = r
		sharedPool -= r
	}

	remainingContributors := len(ordered)
	slots := map[Slot][]string{}
	var records []ContributionRecord
	var errs []error
	for i, c := range ordered {
		// Each still-unrendered contribution gets an equal share of
		// whatever's left in the shared pool, on top of its own
		// reservation — recomputed every iteration so a contribution that
		// ends up rendering short (or empty) hands its unused share
		// forward to the ones still to come, rather than that space
		// simply being lost.
		share := 0
		if remainingContributors > 0 {
			share = sharedPool / remainingContributors
		}
		sharedPool -= share
		budget := reserved[i] + share
		remainingContributors--

		if budget <= 0 {
			continue
		}
		text, err := c.Render(ctx, req, budget)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		text = strings.TrimSpace(text)
		used := len(text)
		if used > budget {
			used = budget
		}
		// Return unused budget (including a contribution that rendered
		// nothing at all) to the shared pool for contributions still to
		// come.
		sharedPool += budget - used
		if text == "" {
			continue
		}
		slot := c.Slot()
		if slot == "" {
			slot = SlotBrief
		}
		slots[slot] = append(slots[slot], text)
		rec := ContributionRecord{
			Name:      c.Name(),
			Slot:      string(slot),
			Priority:  c.Priority(),
			Reserved:  c.Reserved(),
			Budget:    budget,
			Used:      used,
			Truncated: used == budget,
		}
		if sr, ok := c.(SourceReporter); ok {
			rec.Sources = sr.Sources()
		}
		records = append(records, rec)
	}
	return FormatWorkingMemory(slots), records, errs
}

// FormatWorkingMemory encodes filled slots as a YAML document prefixed
// with WorkingMemorySentinel. Empty input returns "". Slot keys are the
// contract the model (and later recall kinds) see; do not rename them
// without updating data/prompts/interviewer.md and data/prompts/friend.md.
func FormatWorkingMemory(slots map[Slot][]string) string {
	doc := workingMemoryDoc{
		Control:  joinSlot(slots[SlotControl]),
		Brief:    joinSlot(slots[SlotBrief]),
		Now:      joinSlot(slots[SlotNow]),
		Episodic: joinSlot(slots[SlotEpisodic]),
		Semantic: joinSlot(slots[SlotSemantic]),
		Implied:  joinSlot(slots[SlotImplied]),
		Topics:   joinSlot(slots[SlotTopics]),
	}
	if doc == (workingMemoryDoc{}) {
		return ""
	}
	raw, err := yaml.Marshal(&doc)
	if err != nil {
		// Fallback: never fail a turn over an envelope encode.
		var parts []string
		for _, s := range []string{doc.Control, doc.Brief, doc.Now, doc.Episodic, doc.Semantic, doc.Implied, doc.Topics} {
			if s != "" {
				parts = append(parts, s)
			}
		}
		return WorkingMemorySentinel + "\n" + strings.Join(parts, "\n\n")
	}
	return WorkingMemorySentinel + "\n" + string(raw)
}

type workingMemoryDoc struct {
	Control  string `yaml:"control,omitempty"`
	Brief    string `yaml:"brief,omitempty"`
	Now      string `yaml:"now,omitempty"`
	Episodic string `yaml:"episodic,omitempty"`
	Semantic string `yaml:"semantic,omitempty"`
	Implied  string `yaml:"implied,omitempty"`
	Topics   string `yaml:"topics,omitempty"`
}

func joinSlot(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n")
}

// IsWorkingMemory reports whether s is (or starts with) an assembled
// working-memory document. Used by the BeforeModelCallback to strip a
// previously injected block from a request so replacement is idempotent.
func IsWorkingMemory(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(s), WorkingMemorySentinel)
}

type wmKey struct{}

// WithWorkingMemory attaches an assembled working-memory document to ctx
// so the realtime BeforeModelCallback can inject it into the outgoing
// LLM request without writing it into the adk session.
func WithWorkingMemory(ctx context.Context, wm string) context.Context {
	if ctx == nil || wm == "" {
		return ctx
	}
	return context.WithValue(ctx, wmKey{}, wm)
}

// WorkingMemoryFrom returns the document attached by WithWorkingMemory, or "".
func WorkingMemoryFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	s, _ := ctx.Value(wmKey{}).(string)
	return s
}

// stableSortByPriorityDesc sorts by Priority() descending, preserving
// relative order among equal priorities (insertion sort — contribution
// counts are always small, at most a handful per turn).
func stableSortByPriorityDesc(cs []Contribution) {
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && cs[j].Priority() > cs[j-1].Priority(); j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}
