package kdctl

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (a *app) traces(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "traces requires show or open")
	}
	switch args[0] {
	case "show":
		return a.tracesShow(args[1:])
	case "open":
		return a.tracesOpen(args[1:])
	default:
		return fail(ExitUsage, "unknown traces command %q", args[0])
	}
}

func (a *app) tracesShow(args []string) error {
	fs := a.flags("traces show")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 1 {
		return fail(ExitUsage, "traces show requires a session id")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	var doc sessionDoc
	path := "/v1/admin/sessions/" + url.PathEscape(fs.Arg(0))
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &doc); err != nil {
		return err
	}
	return a.emit(doc, summarizeSession(doc))
}

func (a *app) tracesOpen(args []string) error {
	fs := a.flags("traces open")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 1 {
		return fail(ExitUsage, "traces open requires a session id")
	}
	raw := a.client.Platform + "/traces/" + url.PathEscape(fs.Arg(0))
	if err := a.open(raw); err != nil {
		fmt.Fprintf(a.io.Err, "Open this URL:\n%s\n", raw)
	}
	return a.emit(map[string]string{"url": raw}, raw)
}

func summarizeSession(doc sessionDoc) string {
	var b strings.Builder
	id := doc.SessionID
	if id == "" {
		id = "(unknown session)"
	}
	fmt.Fprintf(&b, "session %s\n", id)
	if len(doc.Guardrails.Flags) == 0 && len(doc.Guardrails.Hits) == 0 {
		fmt.Fprintf(&b, "no flags\n")
	}
	for _, flag := range doc.Guardrails.Flags {
		fmt.Fprintf(&b, "flagged: %s %s (%d)\n", flag.KDLID, flag.Topic, flag.Hits)
	}
	for key, n := range doc.Guardrails.Hits {
		fmt.Fprintf(&b, "hits: %s=%d\n", key, n)
	}
	gated := 0
	for _, turn := range doc.Turns {
		g := turn.Gate
		if g.KDLID == "" && g.Escalation == "" {
			continue
		}
		gated++
		fmt.Fprintf(&b, "turn %d  input=%s output=%s kdl=%s topic=%s escalation=%s\n",
			turn.Index, g.Input, g.Output, g.KDLID, g.Topic, g.Escalation)
	}
	if gated == 0 {
		fmt.Fprintf(&b, "no gate events\n")
	}
	for _, turn := range doc.Turns {
		if turn.Addressed || turn.Kind != "ambient" {
			continue
		}
		text := []rune(turn.User)
		if len(text) > 120 {
			text = append(text[:120], '…')
		}
		fmt.Fprintf(&b, "turn %d  held, not addressed: %q\n", turn.Index, string(text))
	}
	return b.String()
}

type sessionDoc struct {
	SessionID  string `json:"session_id"`
	Guardrails struct {
		Hits  map[string]int `json:"hits"`
		Flags []struct {
			KDLID string `json:"kdl_id"`
			Topic string `json:"topic"`
			Hits  int    `json:"hits"`
		} `json:"flags"`
	} `json:"guardrails"`
	Turns []struct {
		Index     int    `json:"index"`
		Kind      string `json:"kind"`
		Addressed bool   `json:"addressed"`
		User      string `json:"user"`
		Gate      struct {
			Input      string `json:"input"`
			Output     string `json:"output"`
			KDLID      string `json:"kdl_id"`
			Topic      string `json:"topic"`
			Escalation string `json:"escalation"`
		} `json:"gate"`
	} `json:"turns"`
}

func (a *app) models(args []string) error {
	fs := a.flags("models")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	var opts map[string]any
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.API, "/v1/model-options", nil, &opts); err != nil {
		return err
	}
	var b strings.Builder
	for _, stage := range []string{"stt", "llm", "tts", "memorizer"} {
		raw, ok := opts[stage].(map[string]any)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "%s\n", stage)
		providers, _ := raw["providers"].([]any)
		for _, item := range providers {
			p, _ := item.(map[string]any)
			id, _ := p["id"].(string)
			available, _ := p["available"].(bool)
			mark := "unavailable"
			if available {
				mark = "available"
			}
			fmt.Fprintf(&b, "  %s  %s  %s\n", id, mark, choiceIDs(p["models"]))
			if voices := choiceIDs(p["voices"]); voices != "" {
				fmt.Fprintf(&b, "    voices  %s\n", voices)
			}
		}
	}
	fmt.Fprintf(&b, "embeddings are deployment config (models.embed_provider), not a presence setting\n")
	return a.emit(opts, b.String())
}

func choiceIDs(raw any) string {
	list, _ := raw.([]any)
	var ids []string
	for _, item := range list {
		m, _ := item.(map[string]any)
		id, _ := m["id"].(string)
		if id != "" {
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, ", ")
}
