package harness

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// Budget constants below were re-derived by measuring actual onboarding
// graph content (kodama/onboarding/graph/*.yaml) rather than picked by
// feel: the old 1400/500-char pools were tuned before there was any real
// onboarding copy to render, and turned out to be smaller than an
// operationally complete ONBOARDING STATE block for almost every node in
// the graph (e.g. introduction's `greet` node, plus its on_request
// digressions, renders to ~1100 chars on its own) — see docs/11-worklog.md
// for the measurement notes. Two consequences of that undersizing drove
// this redesign:
//   - The session brief (briefContribution, priority 100) rendered first
//     and could claim the *entire* session-start budget via its optional
//     compiled-page excerpt, leaving the onboarding contribution — which is
//     operationally load-bearing, not just flavour — with nothing.
//   - Even when onboarding did get budget, TruncateExcerpt cuts from the
//     end, so the first thing lost was reliably the "call
//     onboarding_complete_node" instruction, since it was written last.
//
// Contribution.Reserved() (see harness/context/assembler.go) fixes the
// first problem: every contribution gets its floor before priority-based
// sharing of whatever's left. onboardingContribution.Render's field
// ordering (see below: node_id and fact/tool keys before prose, on_request
// digressions compacted to id+short label rather than full goal text)
// fixes the second.

// turnAssemblerBudget is the total character budget for working memory
// injected on every turn (session brief + onboarding state, later recall
// slots) — kept small so the request stays well inside the model's effective
// context regardless of provider, but large enough that both reserved
// floors below (onboardingReservedBudget + briefReservedBudget = 1800) fit
// with room to share. The YAML envelope around slots is not charged here.
const turnAssemblerBudget = 3200

// onboardingReservedBudget is onboardingContribution's guaranteed floor —
// see Contribution.Reserved()'s doc comment for why this exists. Sized to
// the measured worst case across kodama/onboarding/graph/*.yaml (the
// introduction section's nodes, which run ~900-1400 chars with the current
// field set) plus headroom for node_id/records/bank+ref enrichment.
const onboardingReservedBudget = 1200

// briefReservedBudget is briefContribution's guaranteed floor: enough for
// the header, donor/listener name line, and a short first-session note,
// but not the full optional compiled-page excerpt (briefPageChars) or recap — those
// are the "richness" this contribution renders if the shared pool (after
// both floors) has room, not something it's entitled to at the expense of
// onboarding's floor.
const briefReservedBudget = 600

// guardrailReservedBudget is not yet consumed by any contribution — the L0
// guardrail monitor (docs/03-architecture.md §9, not yet implemented) is
// designed to emit its own budgeted Contribution into this same Assembler.
// Recorded here now, ahead of that work landing, so its future floor is
// planned for rather than an afterthought that has to fight the onboarding
// and brief floors for room after the fact.
const guardrailReservedBudget = 400

// briefContribution wraps the existing, unmodified BuildSessionBrief (see
// brief.go) as a promptctx.Contribution — the migration this package's
// worklog entry describes is behavioural, not a rewrite: BuildSessionBrief
// and brief_test.go are untouched, this is purely an adapter.
type briefContribution struct {
	sc      tools.SessionContext
	sources []promptctx.SourceRef
}

func (b *briefContribution) Name() string         { return "session_brief" }
func (b *briefContribution) Slot() promptctx.Slot { return promptctx.SlotBrief }
func (b *briefContribution) Priority() int        { return 100 }
func (b *briefContribution) Reserved() int        { return briefReservedBudget }
func (b *briefContribution) Render(ctx context.Context, req promptctx.Request, budget int) (string, error) {
	text := BuildSessionBrief(ctx, b.sc, req.Role, req.DonorName)
	b.sources = collectBriefSources(ctx, b.sc, req.Role)
	return tools.TruncateExcerpt(text, budget), nil
}

func (b *briefContribution) Sources() []promptctx.SourceRef { return b.sources }

// onboardingContribution renders the donor onboarding graph's current
// frontier as a compact, non-LLM block — the control slot alongside the
// session brief, and the one that changes mid-session. Only meaningful for
// the donor/interviewer role — role is checked explicitly in Render rather
// than relying on sc.Onboarding being nil for other roles, since
// SessionHandler.BuildSessionContext wires a non-nil *onboarding.Engine
// unconditionally (see tools.SessionContext.Onboarding's doc comment); the
// role check here is the real gate, not the nil check.
type onboardingContribution struct {
	sc tools.SessionContext
}

func (o onboardingContribution) Name() string         { return "onboarding_state" }
func (o onboardingContribution) Slot() promptctx.Slot { return promptctx.SlotControl }
func (o onboardingContribution) Priority() int        { return 90 }
func (o onboardingContribution) Reserved() int        { return onboardingReservedBudget }

func (o onboardingContribution) Render(ctx context.Context, req promptctx.Request, budget int) (string, error) {
	if req.Role != "donor" || o.sc.Onboarding == nil {
		return "", nil
	}
	fr, facts, ok, err := o.sc.Onboarding.Frontier(ctx, o.sc.PresenceID)
	if err != nil {
		return "", fmt.Errorf("onboarding contribution: %w", err)
	}
	if !ok {
		// Onboarding has run to completion for this presence — nothing to
		// inject from the engine itself, but the donor may still be
		// re-opening a completed self-portrait session to edit an answer,
		// so the client-focus signal (if any) is still worth surfacing.
		if req.ClientFocusActive {
			return tools.TruncateExcerpt(clientFocusLine(req), budget), nil
		}
		return "", nil
	}

	// Field order below is deliberately truncate-safe: TruncateExcerpt cuts
	// from the end, so everything a tool call actually needs — node_id and
	// how to satisfy/advance this node — comes first, and prose that's
	// merely helpful (must_cover, on_request digressions) comes last. If
	// budget is tight enough to force a cut, it should cost detail, never
	// the model's ability to call the right tool with the right id.
	already := req.DeliveredNodeID != "" && req.DeliveredNodeID == fr.Top.ID
	var b strings.Builder
	b.WriteString("ONBOARDING STATE (never read this aloud, never say \"onboarding\" or \"section\" out loud — use this only to decide what to bring up next):\n")
	if req.ClientFocusActive {
		b.WriteString(clientFocusLine(req))
	}
	fmt.Fprintf(&b, "- node_id: %s\n", fr.Top.ID)
	if already {
		b.WriteString(onboardingAlreadyCoveredInstruction(fr.Top))
	} else {
		b.WriteString(onboardingAdvanceInstruction(fr.Top))
	}
	if known := o.knownFactsLine(facts); known != "" {
		b.WriteString(known)
	}
	if line := o.formItemLine(ctx, fr.Top, req); line != "" {
		b.WriteString(line)
	}
	if !already {
		// The on-screen slider is primary. Injecting "Current step goal:
		// administer conversationally" while focused pulls the model back
		// into a spoken quiz.
		instrumentForm := fr.Top.Type == "form" && fr.Top.Bank == "instrument"
		if !(instrumentForm || (req.ClientFocusActive && req.ClientFocusKind == "media")) {
			fmt.Fprintf(&b, "- Current step goal: %s\n", strings.TrimSpace(fr.Top.Goal))
			if len(fr.Top.MustCover) > 0 {
				fmt.Fprintf(&b, "  Should naturally touch on: %s\n", strings.Join(fr.Top.MustCover, "; "))
			}
			if fr.Top.Skippable {
				fmt.Fprintf(&b, "  This step may be skipped (onboarding_skip_node, node_id %q) if the donor isn't interested.\n", fr.Top.ID)
			}
			if len(fr.OnRequest) > 0 {
				var items []string
				for _, n := range fr.OnRequest {
					items = append(items, n.ID+": "+tools.TruncateExcerpt(strings.TrimSpace(n.Goal), 80))
				}
				fmt.Fprintf(&b, "- If the donor asks, you may also cover (node_id in parens): %s\n", strings.Join(items, "; "))
			}
		}
	}

	return tools.TruncateExcerpt(b.String(), budget), nil
}

// clientFocusLine renders the client-reported "the donor is looking at this
// exact question right now" signal (see ClientFocusActive/ClientFocusText,
// sourced from the Flutter self-portrait form via the "questionnaire"
// data-channel topic — backend/internal/livekit.ClientFocus). Placed first
// in the ONBOARDING STATE block: while this is active, the on-screen slider
// — not the voice turn — is the primary way the donor answers, so the
// model's job is to stay silent — not to offer help or pursue the step —
// even though the rest of the block (node_id, tool-call shape) is still
// rendered underneath in case the donor asks a direct question.
func clientFocusLine(req promptctx.Request) string {
	if req.ClientFocusKind == "media" {
		analysis := strings.TrimSpace(req.ClientFocusAnalysis)
		if analysis == "" {
			analysis = "(none yet)"
		}
		note := strings.TrimSpace(req.ClientFocusText)
		if note == "" {
			note = "(none yet)"
		}
		return fmt.Sprintf(
			"- The donor is currently reviewing photos or videos they are about to add to their story. These files are not ingested yet. "+
				"Pause the current onboarding step — do not call onboarding_complete_node, onboarding_skip_node, or onboarding_record for that step, and do not pursue its goal until they finish or cancel. "+
				"Help them describe who is in the material, when and where it was made, and why it matters. Never mention staging, filesystems, or \"the memorome\". "+
				"Draft understanding: %q. Donor's written note so far: %q.\n",
			analysis, note,
		)
	}
	return fmt.Sprintf(
		"- The donor is looking at this question on the self-portrait form and answers it there, without you: %q. "+
			"Stay silent. Do not offer help, do not say you are here, do not comment on the question, and do not fill a pause. "+
			"Speak only if they ask you a direct question or explicitly dictate an answer; then answer only that and stop. "+
			"Call onboarding_answer only when they explicitly dictate an answer different from the slider.\n",
		strings.TrimSpace(req.ClientFocusText),
	)
}

// onboardingAdvanceInstruction renders the tool call this node is
// completed/answered with, for a step the agent has not yet spoken this
// session. Tailored to how the node is actually satisfied: a form node is
// answered item-by-item via onboarding_answer against its instrument/module
// bank; a node with declared `records` needs those facts recorded via
// onboarding_record before onboarding_complete_node; a node whose success
// is the engine's own simple is_set shape (e.g. introduction's `greet`,
// whose `records` list is empty) is satisfied by the engine automatically
// once the goal is covered and onboarding_complete_node is called — still
// worth naming so the model isn't left guessing why no onboarding_record
// call is expected.
func onboardingAdvanceInstruction(n onboarding.Node) string {
	switch {
	case n.Type == "form" && n.Bank == "instrument":
		return fmt.Sprintf("- The donor answers this instrument on the on-screen form (bank=%q, ref=%q); it completes itself once every item is answered. Stay silent. Do not offer help, do not say you are here, do not read items, and do not speak unless they ask a direct question or explicitly dictate an answer. If they dictate one, call onboarding_answer for that item and do not add anything else.\n", n.Bank, n.Ref)
	case n.Type == "form":
		return fmt.Sprintf("- Administer this step's items one at a time via onboarding_answer (bank=%q, ref=%q); it completes itself once every item is answered.\n", n.Bank, n.Ref)
	case n.Type == "ask" && len(n.Records) > 0:
		return fmt.Sprintf("- Call onboarding_record for each of: %s. The step completes itself once the required facts are recorded; onboarding_complete_node (node_id %q) is optional.\n", strings.Join(n.Records, ", "), n.ID)
	case len(n.Records) > 0:
		return fmt.Sprintf("- Call onboarding_record for each of: %s — then onboarding_complete_node (node_id %q) once the goal is genuinely covered.\n", strings.Join(n.Records, ", "), n.ID)
	default:
		if fact, ok := n.SimpleSuccessFact(); ok {
			return fmt.Sprintf("- Call onboarding_complete_node (node_id %q) once the goal is genuinely covered — this records %s for you.\n", n.ID, fact)
		}
		return fmt.Sprintf("- Call onboarding_complete_node (node_id %q) once the goal is genuinely covered.\n", n.ID)
	}
}

func (o onboardingContribution) formItemLine(ctx context.Context, n onboarding.Node, req promptctx.Request) string {
	if n.Type != "form" || o.sc.Onboarding == nil {
		return ""
	}
	// The native form is the primary L1 path. Never inject the next Likert
	// item for an instrument: that text is what pulled Kodama back into
	// reading the question and offering to help.
	if req.ClientFocusActive || n.Bank == "instrument" {
		return ""
	}
	item, ok, err := o.sc.Onboarding.NextUnansweredItem(ctx, o.sc.PresenceID, n.Bank, n.Ref)
	if err != nil || !ok {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "- Next item (item_id %s): %s\n", item.ItemID, strings.TrimSpace(item.Text))
	if item.Instruction != "" {
		fmt.Fprintf(&b, "  Instruction: %s\n", strings.TrimSpace(item.Instruction))
	}
	if item.ResponseType == "open" {
		b.WriteString("  Record the donor's answer as spoken (free text) via onboarding_answer.\n")
	} else if item.Scale != nil {
		labels := ""
		if len(item.Scale.Labels) >= 2 {
			labels = fmt.Sprintf(" (%s … %s)", item.Scale.Labels[0], item.Scale.Labels[len(item.Scale.Labels)-1])
		}
		fmt.Fprintf(&b, "  Map their reply to the nearest scale point %d–%d%s and pass that integer as response.\n", item.Scale.Min, item.Scale.Max, labels)
	}
	return b.String()
}

func (o onboardingContribution) knownFactsLine(facts onboarding.Facts) string {
	if o.sc.Onboarding == nil || len(facts) == 0 {
		return ""
	}
	known := o.sc.Onboarding.Definition().ProfileFacts(facts)
	if len(known) == 0 {
		return ""
	}
	keys := make([]string, 0, len(known))
	for k := range known {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("- known:\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "    %s: %s\n", k, known[k])
	}
	return b.String()
}

// onboardingAlreadyCoveredInstruction is the per-turn injection once the
// agent has already spoken while this node was the frontier. It must not
// re-state the goal as something to pursue — that is what made the
// AI-disclosure repeat every turn.
func onboardingAlreadyCoveredInstruction(n onboarding.Node) string {
	switch {
	case n.Type == "form" && n.Bank == "instrument":
		return fmt.Sprintf("- You already covered this instrument's introduction. The on-screen form is primary. Stay silent. Do not offer help and do not speak again unless the donor asks a direct question or explicitly dictates an answer. If they dictate one, record it via onboarding_answer (bank=%q, ref=%q) and do not add anything else.\n", n.Bank, n.Ref)
	case n.Type == "form":
		return fmt.Sprintf("- You already started this step this session. Do not re-introduce it. Listen for the donor's answer; record items via onboarding_answer (bank=%q, ref=%q). Do not ask the same question again unless they did not answer.\n", n.Bank, n.Ref)
	case len(n.Records) > 0:
		return fmt.Sprintf("- You already asked this this session. Do not repeat the question unless the donor did not answer. Call onboarding_record for each of: %s — then onboarding_complete_node (node_id %q).\n", strings.Join(n.Records, ", "), n.ID)
	default:
		return fmt.Sprintf("- You already delivered this step this session. Do not re-state it (especially any AI-disclosure or explanation you already gave). Call onboarding_complete_node (node_id %q) now and respond only to what the donor just said.\n", n.ID)
	}
}

// buildWorkingMemory assembles the per-turn working-memory document from
// the session brief and, for the donor role, the onboarding contribution.
// Session start, idle nudges, and live turns all use this path — the
// BeforeModelCallback injects the result into the outgoing LLM request
// rather than prefixing user text (see injectWorkingMemory in
// working_memory.go). Listener role is identical to a brief-only assemble,
// since onboardingContribution.Render degrades to "" unless Role is
// "donor".
func buildWorkingMemory(ctx context.Context, sc tools.SessionContext, req promptctx.Request) (string, promptctx.AssembleSnapshot) {
	asm := promptctx.Assembler{Budget: turnAssemblerBudget}
	text, recs, errs := asm.Assemble(ctx, req, &briefContribution{sc: sc}, onboardingContribution{sc: sc})
	logContributionErrors(errs)
	return text, promptctx.AssembleSnapshot{DocumentChars: len(text), Contributions: recs}
}

func logContributionErrors(errs []error) {
	for _, err := range errs {
		if err != nil {
			slog.Warn("context contribution failed", "err", err)
		}
	}
}
