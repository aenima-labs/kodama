// Package onboarding implements the donor onboarding graph: a declarative,
// statically-validated state machine (loaded from versioned YAML, never from
// code) that drives a donor through introduction, questionnaire (L1), and
// interview (L2) sections. See kodama/onboarding/ for the definitions this
// package loads, and docs/03-architecture.md ("Onboarding graph") for the design
// rationale, including the explicit lessons taken from social-pro's
// closures-in-a-PHP-array approach (kept here only as a cautionary reference,
// not a dependency).
//
// The package is split as:
//   - definition.go — YAML types and Load, producing an immutable Definition.
//   - predicate.go   — the small declarative condition language used by
//     node `success` fields and edge `when` guards.
//   - validate.go    — static validation of a loaded Definition.
//   - graph.go        — pure frontier/call-stack computation over a
//     Definition, with no I/O.
//   - engine.go       — the stateful Engine, wiring graph.go's pure logic to
//     the Store interfaces (store.go) that persist state, facts, the call
//     stack, node visits, and questionnaire responses.
package onboarding

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Fact is one entry in the onboarding.yaml fact schema. Every fact
// referenced anywhere in graph/*.yaml (by a node's `records`, a `success`
// predicate, or an edge's `when` predicate) must be declared here —
// Validate rejects any that are not, precisely so a typo'd fact key fails
// fast at build/CI time rather than silently doing nothing at runtime (the
// social-pro failure mode this package is designed to avoid).
type Fact struct {
	Key    string   `yaml:"key"`
	Type   string   `yaml:"type"` // "string" | "bool" | "enum"
	Values []string `yaml:"values,omitempty"`
	// Profile marks crisp identity facts (preferred_name, pronouns, home_location,
	// safety contact) that the engine persists immediately into working
	// memory, presences.display_name, and compiled/voice/identity.md — rather
	// than waiting for the post-session memorizer. Graph-bookkeeping keys
	// (intro.greeted, instrument.*.complete, …) stay false.
	Profile bool `yaml:"profile,omitempty"`
}

// fileRef is the common shape of an entry in onboarding.yaml's `sections`,
// `instruments`, or `modules` lists: an id plus a path to the YAML file
// (relative to the manifest's own directory) that defines it.
type fileRef struct {
	ID   string `yaml:"id"`
	File string `yaml:"file"`
}

// manifest is the raw shape of onboarding.yaml.
type manifest struct {
	Version     int       `yaml:"version"`
	Sections    []fileRef `yaml:"sections"`
	Instruments []fileRef `yaml:"instruments"`
	Modules     []fileRef `yaml:"modules"`
	Facts       []Fact    `yaml:"facts"`
	// Voids is the template-voids file (voids.yaml), relative to the
	// manifest's directory. Empty: the definition has no template voids.
	Voids string `yaml:"voids"`
}

// Predicate is a declarative condition over recorded facts, composed of
// `all`/`any`/`not` — deliberately not a general expression language. See
// predicate.go for evaluation.
type Predicate struct {
	Fact  string      `yaml:"fact,omitempty"`
	Op    string      `yaml:"op,omitempty"`
	Value interface{} `yaml:"value,omitempty"`
	All   []Predicate `yaml:"all,omitempty"`
	Any   []Predicate `yaml:"any,omitempty"`
	Not   *Predicate  `yaml:"not,omitempty"`
}

// Edge is one outgoing transition from a node. When nil, the edge is the
// unconditional fallback and must be the last edge in Next (Validate checks
// this).
type Edge struct {
	When *Predicate `yaml:"when,omitempty"`
	To   string     `yaml:"to"`
}

// Node is one node in a section graph. Not every field applies to every
// Type — see the comment on each graph/*.yaml file for the node-type
// grammar in use, and Validate for which combinations are accepted.
type Node struct {
	ID        string     `yaml:"id"`
	Type      string     `yaml:"type"` // "say" | "ask" | "form" | "checkpoint" | "end"
	Goal      string     `yaml:"goal,omitempty"`
	MustCover []string   `yaml:"must_cover,omitempty"`
	Records   []string   `yaml:"records,omitempty"`
	Success   *Predicate `yaml:"success,omitempty"`
	Skippable bool       `yaml:"skippable,omitempty"`
	OnRequest bool       `yaml:"on_request,omitempty"`

	// Bank/Ref/Sitting apply only to type "form": Bank is "instrument" or
	// "module", Ref is the id of the instrument/module it delegates to
	// (resolved against Definition.Instruments/Modules), Sitting is
	// advisory grouping metadata for the prompt, not engine logic.
	Bank    string `yaml:"bank,omitempty"`
	Ref     string `yaml:"ref,omitempty"`
	Sitting int    `yaml:"sitting,omitempty"`

	Next []Edge `yaml:"next"`
}

// SectionGraph is one section's node set, loaded from one graph/*.yaml file.
type SectionGraph struct {
	ID    string `yaml:"id"`
	Entry string `yaml:"entry"`
	Nodes []Node `yaml:"nodes"`
}

// NodeByID returns the node with the given id, or ok=false if not found.
func (g *SectionGraph) NodeByID(id string) (Node, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

// OnRequestNodes returns every on_request node in this section.
func (g *SectionGraph) OnRequestNodes() []Node {
	var out []Node
	for _, n := range g.Nodes {
		if n.OnRequest {
			out = append(out, n)
		}
	}
	return out
}

// Scale describes an instrument's (or instrument part's) response scale.
type Scale struct {
	Min    int      `yaml:"min"`
	Max    int      `yaml:"max"`
	Labels []string `yaml:"labels,omitempty"`
	Format string   `yaml:"format,omitempty"`
}

// InstrumentItem is one scored item in an instrument. Not every field
// applies to every instrument — e.g. Facet is HEXACO-specific, Value is
// PVQ-specific, Foundation is MFQ-specific, Dimension is ECR-R-specific,
// IntuitiveLure/CorrectAnswer are CRT-2-specific.
type InstrumentItem struct {
	ID            int    `yaml:"id"`
	Facet         string `yaml:"facet,omitempty"`
	Value         string `yaml:"value,omitempty"`
	Foundation    string `yaml:"foundation,omitempty"`
	Dimension     string `yaml:"dimension,omitempty"`
	ReverseScored bool   `yaml:"reverse_scored,omitempty"`
	CatchItem     bool   `yaml:"catch_item,omitempty"`
	Text          string `yaml:"text"`
	IntuitiveLure string `yaml:"intuitive_lure,omitempty"`
	CorrectAnswer string `yaml:"correct_answer,omitempty"`
}

// InstrumentPart groups a subset of an instrument's items under their own
// scale and instruction — used by MFQ-30's two-part (relevance/judgment)
// structure. Instruments without parts put their items directly in Items.
type InstrumentPart struct {
	ID          string           `yaml:"id"`
	Instruction string           `yaml:"instruction"`
	Scale       Scale            `yaml:"scale"`
	Items       []InstrumentItem `yaml:"items"`
}

// Instrument is one L1 psychometric instrument definition.
type Instrument struct {
	ID           string `yaml:"id"`
	Name         string `yaml:"name"`
	Dimension    string `yaml:"dimension,omitempty"`
	InternalOnly bool   `yaml:"internal_only,omitempty"`
	ResponseType string `yaml:"response_type,omitempty"` // "" (scaled) | "open" (CRT-2)
	Scale        *Scale `yaml:"scale,omitempty"`
	Provenance   string `yaml:"provenance,omitempty"`
	// TextSource is "paraphrase" | "literature" | "licensed" — see the
	// licensing note in each instruments/*.yaml file. Kept separate from
	// item metadata specifically so a licensed-text swap never touches
	// facet/value/foundation/reverse_scored assignments or this package's
	// scoring logic.
	TextSource string           `yaml:"text_source"`
	Items      []InstrumentItem `yaml:"items,omitempty"`
	Parts      []InstrumentPart `yaml:"parts,omitempty"`
}

// AllItems flattens Items and every Part's Items into one ordered slice,
// for callers (like item-count validation) that don't care about part
// grouping. Order: bare Items first, then each Part in file order.
func (i *Instrument) AllItems() []InstrumentItem {
	if len(i.Parts) == 0 {
		return i.Items
	}
	var out []InstrumentItem
	out = append(out, i.Items...)
	for _, p := range i.Parts {
		out = append(out, p.Items...)
	}
	return out
}

// ItemCount returns the total number of scored items in the instrument,
// used by the engine to decide when instrument.<id>.complete should be set.
func (i *Instrument) ItemCount() int {
	return len(i.AllItems())
}

// IsOpen reports whether this instrument stores free-text answers (CRT-2)
// rather than a bounded Likert scale.
func (i *Instrument) IsOpen() bool {
	return i.ResponseType == "open"
}

// ItemLookup is one instrument item plus the scale (and optional part
// instruction) that applies to it. Parts inherit their own scale; bare
// Items inherit the instrument-level Scale.
type ItemLookup struct {
	Item        InstrumentItem
	Scale       *Scale
	PartID      string
	Instruction string
}

// LookupItem finds the item with the given string id (matching
// questionnaire_responses.item_id / ItemIDString). ok=false if no such item.
func (i *Instrument) LookupItem(id string) (ItemLookup, bool) {
	for _, item := range i.Items {
		if fmt.Sprint(item.ID) == id {
			return ItemLookup{Item: item, Scale: i.Scale}, true
		}
	}
	for _, part := range i.Parts {
		part := part
		scale := part.Scale
		for _, item := range part.Items {
			if fmt.Sprint(item.ID) == id {
				return ItemLookup{Item: item, Scale: &scale, PartID: part.ID, Instruction: part.Instruction}, true
			}
		}
	}
	return ItemLookup{}, false
}

// ModuleQuestion is one open interview question in an L2 module.
type ModuleQuestion struct {
	ID              int    `yaml:"id"`
	Text            string `yaml:"text"`
	InterviewerNote string `yaml:"interviewer_note,omitempty"`
}

// Module is one L2 Wisdom Protocol interview module.
type Module struct {
	ID        string           `yaml:"id"`
	Name      string           `yaml:"name"`
	Sequence  int              `yaml:"sequence"`
	Questions []ModuleQuestion `yaml:"questions"`
}

// QuestionCount returns the number of questions in the module, used by the
// engine to decide when module.<id>.complete should be set.
func (m *Module) QuestionCount() int {
	return len(m.Questions)
}

// LookupQuestion finds the module question with the given string id.
func (m *Module) LookupQuestion(id string) (ModuleQuestion, bool) {
	for _, q := range m.Questions {
		if fmt.Sprint(q.ID) == id {
			return q, true
		}
	}
	return ModuleQuestion{}, false
}

// Definition is the fully loaded, immutable onboarding graph: the manifest
// plus every section, instrument, and module it references. Construct with
// Load; a Definition returned by Load has not necessarily been validated —
// callers should call Validate (see validate.go) before using it to drive a
// real session, and CI does so via `inv onboarding.validate`.
type Definition struct {
	Version     int
	SectionIDs  []string // in manifest order — the default section sequence
	Sections    map[string]*SectionGraph
	Instruments map[string]*Instrument
	Modules     map[string]*Module
	Facts       map[string]Fact
	// Voids are the template voids from voids.yaml, in file order. The
	// scaffold writes one compiled/voids/ page per entry; the engine reads
	// their elicitation for the interviewer.
	Voids []VoidTemplate
	// VoidsOfferIn lists the sections in which open voids are offered to the
	// interviewer (and void growth nodes are reachable). They are always
	// offered once the journey is complete.
	VoidsOfferIn []string
}

// NextSection returns the section id that follows sectionID in the default
// sequence, or "" if sectionID is the last section (onboarding is complete).
func (d *Definition) NextSection(sectionID string) string {
	for i, id := range d.SectionIDs {
		if id == sectionID && i+1 < len(d.SectionIDs) {
			return d.SectionIDs[i+1]
		}
	}
	return ""
}

// ProfileFacts returns the subset of facts whose schema entry has
// Profile: true and a non-empty current value — the known: map injected
// into working memory and rendered to compiled/voice/identity.md.
func (d *Definition) ProfileFacts(facts Facts) Facts {
	if d == nil || facts == nil {
		return Facts{}
	}
	out := Facts{}
	for k, v := range facts {
		if v == "" {
			continue
		}
		if f, ok := d.Facts[k]; ok && f.Profile {
			out[k] = v
		}
	}
	return out
}

// nodeByID finds a node across every section. Used by CompleteNode's
// idempotent-already-done path, where the node may no longer sit in the
// current section's frontier.
func (d *Definition) nodeByID(id string) (Node, bool) {
	for _, sid := range d.SectionIDs {
		if n, ok := d.Sections[sid].NodeByID(id); ok {
			return n, true
		}
	}
	return Node{}, false
}

// Load reads onboarding.yaml from root and every section/instrument/module
// file it references, returning a fully populated Definition. It does not
// validate cross-references — call Validate separately (Load failing should
// mean "the YAML itself is malformed," Validate failing should mean "the
// graph it describes is unsound").
func Load(root string) (*Definition, error) {
	var m manifest
	if err := readYAML(filepath.Join(root, "onboarding.yaml"), &m); err != nil {
		return nil, fmt.Errorf("onboarding: loading manifest: %w", err)
	}

	def := &Definition{
		Version:     m.Version,
		Sections:    make(map[string]*SectionGraph, len(m.Sections)),
		Instruments: make(map[string]*Instrument, len(m.Instruments)),
		Modules:     make(map[string]*Module, len(m.Modules)),
		Facts:       make(map[string]Fact, len(m.Facts)),
	}

	for _, f := range m.Facts {
		def.Facts[f.Key] = f
	}

	for _, ref := range m.Sections {
		var g SectionGraph
		if err := readYAML(filepath.Join(root, ref.File), &g); err != nil {
			return nil, fmt.Errorf("onboarding: loading section %q: %w", ref.ID, err)
		}
		if g.ID == "" {
			g.ID = ref.ID
		}
		def.Sections[g.ID] = &g
		def.SectionIDs = append(def.SectionIDs, g.ID)
	}

	for _, ref := range m.Instruments {
		var inst Instrument
		if err := readYAML(filepath.Join(root, ref.File), &inst); err != nil {
			return nil, fmt.Errorf("onboarding: loading instrument %q: %w", ref.ID, err)
		}
		if inst.ID == "" {
			inst.ID = ref.ID
		}
		def.Instruments[inst.ID] = &inst
	}

	for _, ref := range m.Modules {
		var mod Module
		if err := readYAML(filepath.Join(root, ref.File), &mod); err != nil {
			return nil, fmt.Errorf("onboarding: loading module %q: %w", ref.ID, err)
		}
		if mod.ID == "" {
			mod.ID = ref.ID
		}
		def.Modules[mod.ID] = &mod
	}

	if m.Voids != "" {
		var vf voidsFile
		if err := readYAML(filepath.Join(root, m.Voids), &vf); err != nil {
			return nil, fmt.Errorf("onboarding: loading voids: %w", err)
		}
		def.Voids = vf.Voids
		def.VoidsOfferIn = vf.OfferIn
	}

	return def, nil
}

// DefaultRoot resolves the onboarding definitions directory the same way
// cmd/kodama/main.go resolves the config directory: an explicit env var
// first, then a walk-up search for candidate onboarding/ directories from
// the current working directory, so `go run ./cmd/kodama` works both from
// the repo root and from backend/. Loading from the filesystem (rather than
// go:embed) is deliberate: onboarding/ lives at the repo root, one level
// above the backend Go module, which go:embed's ".."-free path model cannot
// reach — and it keeps content edits (a new on_request node, a fixed typo)
// from requiring a full rebuild in local dev, matching config/'s behaviour.
func DefaultRoot() string {
	if v := os.Getenv("KODAMA_ONBOARDING_ROOT"); v != "" {
		return v
	}
	candidates := []string{"onboarding", "../onboarding", "../../onboarding", "../../../onboarding"}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "onboarding.yaml")); err == nil {
			return c
		}
	}
	return "onboarding"
}

func readYAML(path string, out interface{}) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
