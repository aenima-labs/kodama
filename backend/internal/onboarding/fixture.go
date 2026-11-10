package onboarding

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ErrNoFixture is returned by LoadPresenceFixture when the fixture set or
// the presence's entry in it does not exist.
var ErrNoFixture = errors.New("onboarding: no such fixture")

// PresenceFixture is one presence's known-good state from
// onboarding/fixtures/<set>.yaml. Persona values (names, answers) are data
// here so renaming a demo persona never touches Go code.
type PresenceFixture struct {
	DisplayName string            `yaml:"display_name" json:"display_name"`
	Status      string            `yaml:"status" json:"status,omitempty"`
	Responses   string            `yaml:"responses" json:"responses,omitempty"`
	Facts       map[string]string `yaml:"facts" json:"facts"`
}

type fixtureSet struct {
	Presences map[string]PresenceFixture `yaml:"presences"`
}

// l1ResponsesFile is onboarding/fixtures/<name>/l1_responses.yaml. Items
// are id → response, except that MFQ-30 groups its items by part and CRT-2
// answers are {answer, classification} (see tasks/onboarding.py).
type l1ResponsesFile struct {
	Responses map[string]map[string]any `yaml:"responses"`
}

// flattenResponses turns one instrument's YAML items into item id →
// response, merging part groups and taking `answer` from answer objects.
func flattenResponses(items map[string]any, out map[string]string) {
	for id, v := range items {
		switch v := v.(type) {
		case map[string]any:
			if answer, ok := v["answer"]; ok {
				out[id] = fmt.Sprint(answer)
			} else {
				flattenResponses(v, out)
			}
		default:
			out[id] = fmt.Sprint(v)
		}
	}
}

var fixtureName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// LoadPresenceFixture reads <root>/fixtures/<set>.yaml and returns slug's
// entry plus its L1 answers (ref → item id → response), when the entry names
// a responses directory.
func LoadPresenceFixture(root, set, slug string) (PresenceFixture, map[string]map[string]string, error) {
	if !fixtureName.MatchString(set) {
		return PresenceFixture{}, nil, fmt.Errorf("%w: invalid fixture name %q", ErrNoFixture, set)
	}
	var fs fixtureSet
	if err := readYAML(filepath.Join(root, "fixtures", set+".yaml"), &fs); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PresenceFixture{}, nil, fmt.Errorf("%w: %s", ErrNoFixture, set)
		}
		return PresenceFixture{}, nil, err
	}
	pf, ok := fs.Presences[slug]
	if !ok {
		return PresenceFixture{}, nil, fmt.Errorf("%w: %s has no entry for %s", ErrNoFixture, set, slug)
	}
	if strings.TrimSpace(pf.DisplayName) == "" {
		return PresenceFixture{}, nil, fmt.Errorf("onboarding: fixture %s/%s: display_name is required", set, slug)
	}
	if pf.Responses == "" {
		return pf, nil, nil
	}
	if !fixtureName.MatchString(pf.Responses) {
		return PresenceFixture{}, nil, fmt.Errorf("onboarding: fixture %s/%s: invalid responses dir %q", set, slug, pf.Responses)
	}
	var rf l1ResponsesFile
	if err := readYAML(filepath.Join(root, "fixtures", pf.Responses, "l1_responses.yaml"), &rf); err != nil {
		return PresenceFixture{}, nil, err
	}
	responses := make(map[string]map[string]string, len(rf.Responses))
	for ref, items := range rf.Responses {
		responses[ref] = map[string]string{}
		flattenResponses(items, responses[ref])
	}
	return pf, responses, nil
}

// ApplyCompleted puts presenceID into a finished onboarding state: it
// records responses (instrument or module ref → item id → response) and
// facts, then walks each section's path from its entry the way a donor
// would, auto-setting only the bookkeeping facts the engine itself would
// set (checkpoint/end nodes, say nodes with nothing to record, form
// completion). Every other fact a node on that path needs (a name, consent)
// must be in facts, or ApplyCompleted fails naming the node. Finally it
// empties the stack, so Status reports complete.
//
// It overwrites whatever is there — a missing state row, a journey stopped
// half-way, or answers recorded over the fixture's — which is what makes a
// fixture a reset rather than a seed.
func (e *Engine) ApplyCompleted(ctx context.Context, presenceID, source string, facts Facts, responses map[string]map[string]string) error {
	refs := make([]string, 0, len(responses))
	for ref := range responses {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		bank := "instrument"
		if _, ok := e.def.Modules[ref]; ok {
			bank = "module"
		}
		for itemID, response := range responses[ref] {
			normalized, _, err := e.validateAnswer(bank, ref, itemID, response)
			if err != nil {
				return err
			}
			if err := e.responses.RecordResponse(ctx, presenceID, ref, itemID, normalized, source, ""); err != nil {
				return fmt.Errorf("onboarding: record response: %w", err)
			}
		}
	}

	keys := make([]string, 0, len(facts))
	for k := range facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := e.persistFact(ctx, presenceID, "", k, strings.TrimSpace(facts[k]), source); err != nil {
			return err
		}
	}

	current, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return fmt.Errorf("onboarding: get facts: %w", err)
	}
	if current == nil {
		current = Facts{}
	}
	setFact := func(key string) error {
		if current[key] == "true" {
			return nil
		}
		if err := e.persistFact(ctx, presenceID, "", key, "true", source); err != nil {
			return err
		}
		current[key] = "true"
		return nil
	}
	for _, sid := range e.def.SectionIDs {
		g := e.def.Sections[sid]
		id := g.Entry
		for steps := 0; ; steps++ {
			if steps > len(g.Nodes) {
				return fmt.Errorf("onboarding: section %s loops at %q", sid, id)
			}
			node, ok := g.NodeByID(id)
			if !ok {
				return fmt.Errorf("onboarding: section %s has no node %q", sid, id)
			}
			if node.Type == "form" {
				if err := setFact(fmt.Sprintf("%s.%s.complete", node.Bank, node.Ref)); err != nil {
					return err
				}
			}
			if !node.Success.Eval(current) {
				key, simple := node.Success.isSimpleIsSet()
				if !simple || !(satisfiesStructurally(node) || node.Type == "form") {
					return fmt.Errorf("onboarding: fixture leaves step %q incomplete; add its facts (%v)", node.ID, node.Records)
				}
				if err := setFact(key); err != nil {
					return err
				}
			}
			if node.Type == "end" {
				return fmt.Errorf("onboarding: fixture path ends at %q; check its facts", node.ID)
			}
			next, terminal, err := resolveNext(node, current)
			if err != nil {
				return err
			}
			if terminal {
				break
			}
			id = next
		}
	}

	stack, err := e.stack.GetStack(ctx, presenceID)
	if err != nil {
		return fmt.Errorf("onboarding: get stack: %w", err)
	}
	for _, nodeID := range stack {
		if err := e.visits.ExitNode(ctx, presenceID, nodeID, OutcomeCompleted); err != nil {
			return fmt.Errorf("onboarding: exit node: %w", err)
		}
	}
	last := e.def.SectionIDs[len(e.def.SectionIDs)-1]
	if err := e.state.SetState(ctx, State{PresenceID: presenceID, GraphVersion: e.def.Version, Section: last, UpdatedAt: time.Now()}); err != nil {
		return fmt.Errorf("onboarding: set state: %w", err)
	}
	if err := e.stack.SetStack(ctx, presenceID, nil); err != nil {
		return fmt.Errorf("onboarding: clear stack: %w", err)
	}
	e.refreshIdentity(ctx, presenceID, "preferred_name")
	return nil
}
