package onboarding

import (
	"context"
	"fmt"
)

// TaskState is the reviewable-task-list state for one onboarding node.
type TaskState string

const (
	TaskLocked    TaskState = "locked"
	TaskPending   TaskState = "pending"
	TaskActive    TaskState = "active"
	TaskSkippable TaskState = "skippable"
	TaskDone      TaskState = "done"
)

// Task is one row of the donor-app status screen: a graph node plus its
// current progress. Form nodes carry answered/total so the UI can show
// "HEXACO 12/100" without a second round-trip.
type Task struct {
	ID        string    `json:"id"`
	Section   string    `json:"section"`
	Type      string    `json:"type"`
	Goal      string    `json:"goal,omitempty"`
	State     TaskState `json:"state"`
	Skippable bool      `json:"skippable"`
	OnRequest bool      `json:"on_request,omitempty"`
	Bank      string    `json:"bank,omitempty"`
	Ref       string    `json:"ref,omitempty"`
	Answered  int       `json:"answered,omitempty"`
	Total     int       `json:"total,omitempty"`
}

// FormProgress is the compact form chip attached to Status when the
// frontier is a form (or a skippable intro whose next node is a form).
type FormProgress struct {
	Bank      string `json:"bank"`
	Ref       string `json:"ref"`
	NodeID    string `json:"node_id"`
	Answered  int    `json:"answered"`
	Total     int    `json:"total"`
	NeedsSkip string `json:"needs_skip,omitempty"`
}

// Status is the reviewable task list for one presence: current frontier
// plus every introduction/questionnaire/interview node as a task.
type Status struct {
	Complete     bool          `json:"complete"`
	Section      string        `json:"section,omitempty"`
	NodeID       string        `json:"node_id,omitempty"`
	Goal         string        `json:"goal,omitempty"`
	GraphVersion int           `json:"graph_version"`
	Tasks        []Task        `json:"tasks"`
	Form         *FormProgress `json:"form,omitempty"`
	Ask          *AskProgress  `json:"ask,omitempty"`
}

// AskField is one typed slot on an ask-node form.
type AskField struct {
	Key      string `json:"key"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Value    string `json:"value,omitempty"`
	Label    string `json:"label,omitempty"`
}

// AskProgress is the compact payload for the current ask-node, used by
// GET /onboarding/ask and the native AskFormScreen.
type AskProgress struct {
	NodeID string     `json:"node_id"`
	Goal   string     `json:"goal,omitempty"`
	Fields []AskField `json:"fields"`
}

// PromptItem is the single unanswered item the voice contribution injects
// so the interviewer can actually read the next HEXACO/PVQ/… statement
// instead of inventing one.
type PromptItem struct {
	ItemID       string
	Text         string
	Scale        *Scale
	ResponseType string
	PartID       string
	Instruction  string
}

// Status builds the reviewable task list for presenceID. Safe to call
// before the donor has started — ensureInitialized seeds the first section.
func (e *Engine) Status(ctx context.Context, presenceID string) (Status, error) {
	st, stack, err := e.ensureInitialized(ctx, presenceID)
	if err != nil {
		return Status{}, err
	}
	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return Status{}, fmt.Errorf("onboarding: get facts: %w", err)
	}
	if facts == nil {
		facts = Facts{}
	}

	out := Status{GraphVersion: st.GraphVersion}
	// A void the donor entered after finishing (only growth frames on the
	// stack) does not reopen onboarding.
	if journeyComplete(stack) {
		out.Complete = true
		out.Tasks = e.buildTasks(ctx, presenceID, facts, "", "")
		return out, nil
	}
	fr, err := e.frontier(ctx, presenceID, st, stack)
	if err != nil {
		return Status{}, err
	}
	out.Section = fr.Section
	out.NodeID = fr.Top.ID
	out.Goal = fr.Top.Goal
	out.Tasks = e.buildTasks(ctx, presenceID, facts, fr.Section, fr.Top.ID)
	form, err := e.currentFormProgress(ctx, presenceID, fr)
	if err != nil {
		return Status{}, err
	}
	out.Form = form
	ask, err := e.currentAskProgress(ctx, presenceID, fr)
	if err != nil {
		return Status{}, err
	}
	out.Ask = ask
	return out, nil
}

// CurrentForm returns the instrument/module the donor can fill right now:
// the frontier form, or the form immediately after a skippable say intro.
// ok=false when the frontier is not a form (and not a skippable intro
// leading to one). NeedsSkip is the skippable intro's node id when the
// caller must SkipNode it before the form is the frontier.
func (e *Engine) CurrentForm(ctx context.Context, presenceID string) (form FormProgress, ok bool, err error) {
	fr, _, frontierOK, err := e.Frontier(ctx, presenceID)
	if err != nil || !frontierOK {
		return FormProgress{}, false, err
	}
	fp, err := e.currentFormProgress(ctx, presenceID, fr)
	if err != nil || fp == nil {
		return FormProgress{}, false, err
	}
	return *fp, true, nil
}

// CurrentAsk returns the ask-node the donor can fill right now. ok=false
// when the frontier is not type "ask".
func (e *Engine) CurrentAsk(ctx context.Context, presenceID string) (ask AskProgress, ok bool, err error) {
	fr, _, frontierOK, err := e.Frontier(ctx, presenceID)
	if err != nil || !frontierOK {
		return AskProgress{}, false, err
	}
	ap, err := e.currentAskProgress(ctx, presenceID, fr)
	if err != nil || ap == nil {
		return AskProgress{}, false, err
	}
	return *ap, true, nil
}

func (e *Engine) currentAskProgress(ctx context.Context, presenceID string, fr Frontier) (*AskProgress, error) {
	if fr.Top.Type != "ask" {
		return nil, nil
	}
	facts, err := e.facts.GetFacts(ctx, presenceID)
	if err != nil {
		return nil, fmt.Errorf("onboarding: get facts: %w", err)
	}
	ap := e.askProgressFor(fr.Top, facts)
	return &ap, nil
}

// askProgressFor renders node's fields with their current values. Facts may
// be nil.
func (e *Engine) askProgressFor(node Node, facts Facts) AskProgress {
	required := node.successFactKeys()
	fields := make([]AskField, 0, len(node.Records))
	for _, key := range node.Records {
		fact, ok := e.def.Facts[key]
		typ := "string"
		if ok {
			typ = fact.Type
		}
		fields = append(fields, AskField{
			Key:      key,
			Type:     typ,
			Required: required[key],
			Value:    facts[key],
			Label:    askFieldLabel(key),
		})
	}
	return AskProgress{NodeID: node.ID, Goal: node.Goal, Fields: fields}
}

func askFieldLabel(key string) string {
	switch key {
	case "preferred_name":
		return "What should we call you?"
	case "pronouns":
		return "Pronouns"
	case "safety_contact.name":
		return "Safety contact name"
	case "safety_contact.method":
		return "How to reach them"
	case "home_location":
		return "General location"
	default:
		return key
	}
}

func (e *Engine) currentFormProgress(ctx context.Context, presenceID string, fr Frontier) (*FormProgress, error) {
	node := fr.Top
	needsSkip := ""
	if node.Type != "form" {
		if !node.Skippable || node.Type != "say" {
			return nil, nil
		}
		next, terminal, err := resolveNext(node, Facts{})
		if err != nil || terminal {
			return nil, err
		}
		g := e.def.Sections[fr.Section]
		n, found := g.NodeByID(next)
		if !found || n.Type != "form" {
			return nil, nil
		}
		node = n
		needsSkip = fr.Top.ID
	}
	answered, total, err := e.formCounts(ctx, presenceID, node.Bank, node.Ref)
	if err != nil {
		return nil, err
	}
	return &FormProgress{
		Bank: node.Bank, Ref: node.Ref, NodeID: node.ID,
		Answered: answered, Total: total, NeedsSkip: needsSkip,
	}, nil
}

func (e *Engine) formCounts(ctx context.Context, presenceID, bank, ref string) (answered, total int, err error) {
	switch bank {
	case "instrument":
		inst, ok := e.def.Instruments[ref]
		if !ok {
			return 0, 0, fmt.Errorf("onboarding: unknown instrument %q", ref)
		}
		total = inst.ItemCount()
	case "module":
		mod, ok := e.def.Modules[ref]
		if !ok {
			return 0, 0, fmt.Errorf("onboarding: unknown module %q", ref)
		}
		total = mod.QuestionCount()
	default:
		return 0, 0, fmt.Errorf("onboarding: unknown bank %q", bank)
	}
	answered, err = e.responses.CountResponses(ctx, presenceID, ref)
	return answered, total, err
}

// NextUnansweredItem returns the first item in bank/ref that this presence
// has not yet answered, for the voice contribution to inject. ok=false
// when every item is answered (or the bank/ref is unknown).
func (e *Engine) NextUnansweredItem(ctx context.Context, presenceID, bank, ref string) (PromptItem, bool, error) {
	responses, err := e.responses.GetResponses(ctx, presenceID, ref)
	if err != nil {
		return PromptItem{}, false, err
	}
	switch bank {
	case "instrument":
		inst, ok := e.def.Instruments[ref]
		if !ok {
			return PromptItem{}, false, fmt.Errorf("onboarding: unknown instrument %q", ref)
		}
		for _, item := range inst.AllItems() {
			id := fmt.Sprint(item.ID)
			if _, done := responses[id]; done {
				continue
			}
			look, _ := inst.LookupItem(id)
			return PromptItem{
				ItemID:       id,
				Text:         item.Text,
				Scale:        look.Scale,
				ResponseType: inst.ResponseType,
				PartID:       look.PartID,
				Instruction:  look.Instruction,
			}, true, nil
		}
		return PromptItem{}, false, nil
	case "module":
		mod, ok := e.def.Modules[ref]
		if !ok {
			return PromptItem{}, false, fmt.Errorf("onboarding: unknown module %q", ref)
		}
		for _, q := range mod.Questions {
			id := fmt.Sprint(q.ID)
			if _, done := responses[id]; done {
				continue
			}
			return PromptItem{ItemID: id, Text: q.Text, ResponseType: "open"}, true, nil
		}
		return PromptItem{}, false, nil
	default:
		return PromptItem{}, false, fmt.Errorf("onboarding: unknown bank %q", bank)
	}
}

func (e *Engine) buildTasks(ctx context.Context, presenceID string, facts Facts, currentSection, currentNode string) []Task {
	var tasks []Task
	seenCurrent := currentSection == "" && currentNode == ""
	// Once the current node is passed, remaining linear nodes are locked
	// until the frontier reaches them. on_request nodes stay pending in
	// the current section.
	for _, sectionID := range e.def.SectionIDs {
		g := e.def.Sections[sectionID]
		sectionReached := false
		for i, sid := range e.def.SectionIDs {
			if sid == sectionID {
				if currentSection == "" {
					sectionReached = true // complete: everything "reached"
				} else {
					for j, cs := range e.def.SectionIDs {
						if cs == currentSection {
							sectionReached = i <= j
							break
						}
					}
				}
				break
			}
		}
		_ = sectionReached
		for _, n := range g.Nodes {
			task := Task{
				ID: n.ID, Section: sectionID, Type: n.Type,
				Goal: n.Goal, Skippable: n.Skippable, OnRequest: n.OnRequest,
				Bank: n.Bank, Ref: n.Ref,
			}
			if n.Type == "form" {
				answered, total, err := e.formCounts(ctx, presenceID, n.Bank, n.Ref)
				if err == nil {
					task.Answered = answered
					task.Total = total
				}
			}
			done := e.nodeLooksDone(n, facts)
			switch {
			case currentSection == "" && currentNode == "" && n.Type == "end" && !done:
				// A finished journey did not take this exit (consent
				// declined); it is not one of the donor's steps.
				task.State = TaskLocked
			case currentSection == "" && currentNode == "":
				task.State = TaskDone
			case n.ID == currentNode && sectionID == currentSection:
				if n.Skippable {
					task.State = TaskSkippable
				} else {
					task.State = TaskActive
				}
				seenCurrent = true
			case done:
				task.State = TaskDone
			case n.OnRequest && sectionID == currentSection:
				task.State = TaskPending
			case !seenCurrent && sectionID == currentSection:
				// Linear nodes listed before the current node that aren't
				// done were skipped or structurally passed.
				task.State = TaskDone
			case seenCurrent:
				task.State = TaskLocked
			default:
				// Later section, or earlier section not yet current.
				if sectionBefore(e.def.SectionIDs, sectionID, currentSection) {
					task.State = TaskDone
				} else {
					task.State = TaskLocked
				}
			}
			tasks = append(tasks, task)
		}
	}
	return tasks
}

func sectionBefore(ids []string, a, current string) bool {
	ai, ci := -1, -1
	for i, id := range ids {
		if id == a {
			ai = i
		}
		if id == current {
			ci = i
		}
	}
	return ai >= 0 && ci >= 0 && ai < ci
}

func (e *Engine) nodeLooksDone(n Node, facts Facts) bool {
	if n.Type == "form" {
		return facts[fmt.Sprintf("%s.%s.complete", n.Bank, n.Ref)] == "true"
	}
	if n.Success != nil {
		return n.Success.Eval(facts)
	}
	for _, key := range n.Records {
		if facts[key] == "" {
			return false
		}
	}
	return len(n.Records) > 0
}
