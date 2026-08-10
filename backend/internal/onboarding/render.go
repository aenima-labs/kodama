package onboarding

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// RenderMermaid renders the full Definition as a single mermaid flowchart,
// one subgraph per section, for human review (`inv onboarding.graph`). This
// is the "renderable as a diagram" property the plan calls for — a
// definition that can only be understood by reading 400 lines of nested
// PHP-array closures (as social-pro's onboarding config is) cannot be
// reviewed this way.
func RenderMermaid(def *Definition) string {
	var b strings.Builder
	b.WriteString("flowchart TB\n")
	for _, sectionID := range def.SectionIDs {
		g := def.Sections[sectionID]
		fmt.Fprintf(&b, "    subgraph %s [%s]\n", mermaidID("section_"+sectionID), sectionID)

		ids := make([]string, 0, len(g.Nodes))
		for _, n := range g.Nodes {
			ids = append(ids, n.ID)
		}
		sort.Strings(ids)
		for _, id := range ids {
			n, _ := g.NodeByID(id)
			shape := nodeShape(n)
			fmt.Fprintf(&b, "        %s%s\n", mermaidID(sectionID+"_"+n.ID), shape)
		}
		for _, id := range ids {
			n, _ := g.NodeByID(id)
			for _, e := range n.Next {
				label := ""
				if e.When != nil {
					label = fmt.Sprintf("|%q|", summarizePredicate(e.When))
				}
				fmt.Fprintf(&b, "        %s -->%s %s\n",
					mermaidID(sectionID+"_"+n.ID), label, mermaidID(sectionID+"_"+e.To))
			}
			if n.OnRequest {
				fmt.Fprintf(&b, "        %s -.->|on_request| %s\n",
					mermaidID(sectionID+"_"+g.Entry), mermaidID(sectionID+"_"+n.ID))
			}
		}
		b.WriteString("    end\n")
	}
	for i := 0; i+1 < len(def.SectionIDs); i++ {
		from := def.SectionIDs[i]
		to := def.SectionIDs[i+1]
		fg := def.Sections[from]
		tg := def.Sections[to]
		// Find the section's terminal node(s) — those with no outgoing
		// edges and not on_request — to draw the cross-section edge from
		// something meaningful rather than the subgraph box itself.
		for _, n := range fg.Nodes {
			if len(n.Next) == 0 && !n.OnRequest {
				fmt.Fprintf(&b, "    %s --> %s\n", mermaidID(from+"_"+n.ID), mermaidID(to+"_"+tg.Entry))
			}
		}
	}
	return b.String()
}

func nodeShape(n Node) string {
	label := n.ID
	switch n.Type {
	case "checkpoint":
		return fmt.Sprintf("((%s))", label)
	case "end":
		return fmt.Sprintf("([%s])", label)
	case "form":
		return fmt.Sprintf("[[%s: %s/%s]]", label, n.Bank, n.Ref)
	default:
		if n.OnRequest {
			return fmt.Sprintf("{{%s}}", label)
		}
		return fmt.Sprintf("[%s]", label)
	}
}

var nonAlnum = regexp.MustCompile(`[^a-zA-Z0-9_]`)

// mermaidID sanitizes a graph/node id into a valid mermaid node identifier
// (no spaces, dashes become underscores) — see the mermaid syntax notes:
// node ids must not contain spaces or most punctuation.
func mermaidID(s string) string {
	return nonAlnum.ReplaceAllString(s, "_")
}

// summarizePredicate renders a short human-readable label for an edge
// guard, used only for the mermaid diagram — not a general predicate
// printer.
func summarizePredicate(p *Predicate) string {
	if p == nil {
		return ""
	}
	if f, ok := p.isSimpleIsSet(); ok {
		return f + " set"
	}
	if p.Op == "eq" {
		return fmt.Sprintf("%s=%v", p.Fact, p.Value)
	}
	if p.Op == "neq" {
		return fmt.Sprintf("%s!=%v", p.Fact, p.Value)
	}
	return p.Op
}
