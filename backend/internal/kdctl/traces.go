package kdctl

import (
	"encoding/json"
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
	// --json prints the whole session document, turns included.
	var raw json.RawMessage
	path := "/v1/admin/sessions/" + url.PathEscape(fs.Arg(0))
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &raw); err != nil {
		return err
	}
	var doc sessionDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fail(ExitFailure, "the session document is not valid JSON")
	}
	return a.emit(raw, summarizeSession(doc))
}

func (a *app) sessions(args []string) error {
	if len(args) == 0 || args[0] != "list" {
		return fail(ExitUsage, "sessions requires list")
	}
	fs := a.flags("sessions list")
	presence := fs.String("presence", "", "presence slug (optional)")
	limit := fs.Int("limit", 20, "how many recent sessions")
	if err := fs.Parse(args[1:]); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	q := url.Values{"limit": {fmt.Sprint(*limit)}}
	if *presence != "" {
		p, err := a.requirePresence(*presence)
		if err != nil {
			return err
		}
		q.Set("presence_id", p.ID)
	}
	var list struct {
		Sessions []struct {
			SessionID    string  `json:"session_id"`
			PresenceSlug string  `json:"presence_slug"`
			Kind         string  `json:"kind"`
			Role         string  `json:"role"`
			CreatedAt    string  `json:"created_at"`
			EndedAt      *string `json:"ended_at"`
			Status       string  `json:"status"`
			UserTurns    int     `json:"user_turns"`
		} `json:"sessions"`
	}
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/sessions?"+q.Encode(), nil, &list); err != nil {
		return err
	}
	var b strings.Builder
	for _, s := range list.Sessions {
		fmt.Fprintf(&b, "%s  %s  %s  %s  %s  %d turns\n", s.SessionID, s.CreatedAt, s.PresenceSlug, s.Role, s.Status, s.UserTurns)
	}
	return a.emit(list.Sessions, b.String())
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
