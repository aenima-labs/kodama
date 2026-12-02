package promptctx

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/template"
)

// Budgets for one working-memory document. The floors were sized against
// the onboarding graph: a control block is often ~900–1400 characters, and
// truncation keeps the start of the slot (node id and the tool line).
const (
	TurnAssemblerBudget      = 3200
	OnboardingReservedBudget = 1200
	BriefReservedBudget      = 600
	// RecallReservedBudget is the floor of the semantic slot (docs/12-cognition.md §8). The
	// three floors sum to 2800, inside TurnAssemblerBudget. In a listener
	// session the control slot is empty and its floor returns to the pool,
	// so recalled pages usually get far more than this.
	RecallReservedBudget = 1000
	// VoidsReservedBudget is the floor of the voids contribution to the
	// control slot, enough for the guidance and the top void. With the
	// floors above it sums to 3100, inside TurnAssemblerBudget.
	VoidsReservedBudget = 300
	// VoidsBudget caps the voids contribution (about 250 tokens), however
	// much of the turn budget is left: a few voids to elicit, not a list
	// to read out.
	VoidsBudget = 1000
	// VoidsMaxItems caps how many voids one turn offers.
	VoidsMaxItems = 5
	// Slot priorities. Control and the brief outrank recalled pages.
	briefPriority      = 100
	onboardingPriority = 90
	voidsPriority      = 85
	recallPriority     = 80
)

//go:embed templates/*.tmpl
var templateFS embed.FS

var templates = template.Must(template.New("promptctx").Funcs(template.FuncMap{
	"truncate": func(n int, s string) string { return truncateExcerpt(s, n) },
	"join": func(sep string, items []string) string {
		return strings.Join(items, sep)
	},
	"quote": strconv.Quote,
	"sub": func(a, b int) int {
		return a - b
	},
}).ParseFS(templateFS, "templates/*.tmpl"))

func execTemplate(name string, data any) (string, error) {
	var b strings.Builder
	if err := templates.ExecuteTemplate(&b, name, data); err != nil {
		return "", fmt.Errorf("render %s: %w", name, err)
	}
	return strings.TrimSpace(b.String()), nil
}

// RenderUser materializes the user message for this turn.
// A live turn copies UserText. Synthetic turns execute their template.
func RenderUser(turn Turn) (string, error) {
	switch turn.Kind {
	case "", KindLive:
		return turn.UserText, nil
	case KindSpeakFirst:
		return execTemplate("speak_first.tmpl", turn.Onboarding)
	case KindIdleNudge:
		return execTemplate("idle_nudge.tmpl", nil)
	case KindMediaNudge:
		return execTemplate("media_nudge.tmpl", nil)
	default:
		return "", fmt.Errorf("render user: unknown kind %q", turn.Kind)
	}
}

// RenderOnboarding executes the control-slot template and truncates to budget.
// budget <= 0 returns an empty string.
func RenderOnboarding(view OnboardingView, budget int) (string, error) {
	if budget <= 0 {
		return "", nil
	}
	text, err := execTemplate("onboarding_state.tmpl", view)
	if err != nil {
		return "", err
	}
	return truncateExcerpt(text, budget), nil
}

// RenderVoids renders the voids contribution within budget characters
// (capped at VoidsBudget): the guidance, then whole void lines in the order
// given, as many as fit, at most VoidsMaxItems. A void that does not fit is
// left out, never cut, so a node_id the model sees is always complete. No
// offered void, or no room for the guidance and one void, renders "".
func RenderVoids(view VoidsView, budget int) (string, error) {
	if budget > VoidsBudget {
		budget = VoidsBudget
	}
	if budget <= 0 || len(view.Offered) == 0 {
		return "", nil
	}
	head, err := execTemplate("voids_head", nil)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(head)
	lines := 0
	for _, v := range view.Offered {
		if lines == VoidsMaxItems {
			break
		}
		line, err := execTemplate("void_line", v)
		if err != nil {
			return "", err
		}
		if b.Len()+1+len(line) > budget {
			continue
		}
		b.WriteString("\n")
		b.WriteString(line)
		lines++
	}
	if lines == 0 {
		return "", nil
	}
	return b.String(), nil
}

// voidsContribution packs whole void lines into the budget the assembler
// hands it, rather than cutting the text at the end.
type voidsContribution struct {
	view VoidsView
}

func (voidsContribution) Name() string  { return "voids" }
func (voidsContribution) Slot() Slot    { return SlotControl }
func (voidsContribution) Priority() int { return voidsPriority }
func (voidsContribution) Reserved() int { return VoidsReservedBudget }
func (v voidsContribution) Render(_ context.Context, _ Request, budget int) (string, error) {
	return RenderVoids(v.view, budget)
}

// RenderWorkingMemory executes the slot templates, applies the turn budget,
// and returns the YAML document. Call it when writing the request, not before.
func RenderWorkingMemory(turn Turn) (string, error) {
	brief, err := execTemplate("session_brief.tmpl", turn.Brief)
	if err != nil {
		return "", err
	}
	onboarding, err := execTemplate("onboarding_state.tmpl", turn.Onboarding)
	if err != nil {
		return "", err
	}
	recall, err := execTemplate("recall_semantic.tmpl", turn.Recall)
	if err != nil {
		return "", err
	}
	asm := Assembler{Budget: TurnAssemblerBudget}
	assembly, errs := asm.Assemble(context.Background(), Request{},
		textContribution{name: "session_brief", slot: SlotBrief, priority: briefPriority, reserved: BriefReservedBudget, text: brief},
		textContribution{name: "onboarding_state", slot: SlotControl, priority: onboardingPriority, reserved: OnboardingReservedBudget, text: onboarding},
		voidsContribution{view: turn.Voids},
		textContribution{name: "recall_semantic", slot: SlotSemantic, priority: recallPriority, reserved: RecallReservedBudget, text: recall},
	)
	if err := errors.Join(errs...); err != nil {
		return assembly.Text, err
	}
	return assembly.Text, nil
}

type textContribution struct {
	name     string
	slot     Slot
	priority int
	reserved int
	text     string
}

func (t textContribution) Name() string  { return t.name }
func (t textContribution) Slot() Slot    { return t.slot }
func (t textContribution) Priority() int { return t.priority }
func (t textContribution) Reserved() int { return t.reserved }
func (t textContribution) Render(_ context.Context, _ Request, budget int) (string, error) {
	if budget <= 0 || t.text == "" {
		return "", nil
	}
	return truncateExcerpt(t.text, budget), nil
}

func truncateExcerpt(s string, n int) string {
	if n < 0 {
		n = 0
	}
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndex(s[:n], " ")
	if cut < n/2 {
		cut = n
	}
	return s[:cut] + "..."
}
