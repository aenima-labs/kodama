package kdctl

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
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
	if len(args) == 0 {
		return fail(ExitUsage, "sessions requires list or delete")
	}
	switch args[0] {
	case "list":
		return a.sessionsList(args[1:])
	case "delete":
		return a.sessionsDelete(args[1:])
	default:
		return fail(ExitUsage, "unknown sessions command %q", args[0])
	}
}

func (a *app) sessionsList(args []string) error {
	fs := a.flags("sessions list")
	presence := fs.String("presence", "", "presence slug (optional)")
	limit := fs.Int("limit", 20, "how many recent sessions")
	if err := fs.Parse(args); err != nil {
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
			ListenerID   string  `json:"listener_id"`
			Deleted      *string `json:"content_deleted_at"`
		} `json:"sessions"`
		Total int `json:"total"`
	}
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/sessions?"+q.Encode(), nil, &list); err != nil {
		return err
	}
	var b strings.Builder
	for _, s := range list.Sessions {
		listener := s.ListenerID
		if listener == "" {
			listener = "-"
		}
		fmt.Fprintf(&b, "%s  %s  %s  %s  %s  %s  %d turns", s.SessionID, s.CreatedAt, s.PresenceSlug, s.Role, listener, s.Status, s.UserTurns)
		if s.Deleted != nil {
			fmt.Fprintf(&b, "  content deleted %s", *s.Deleted)
		}
		b.WriteString("\n")
	}
	if err := a.emit(list.Sessions, b.String()); err != nil {
		return err
	}
	// On stderr, so --json output stays a plain list.
	if n := len(list.Sessions); list.Total > n {
		fmt.Fprintf(a.io.Err, "showing the newest %d of %d sessions (--limit goes up to 200)\n", n, list.Total)
	}
	return nil
}

// sessionsDelete deletes the content of a presence's listener sessions:
// their turns, traces and transcripts, and the compiled memory folder of a
// listener with no session left. The session rows keep their counts.
// Without --yes it is a dry run.
func (a *app) sessionsDelete(args []string) error {
	fs := a.flags("sessions delete")
	presence := fs.String("presence", "", "presence slug")
	listener := fs.String("listener", "", "only this listener's sessions")
	from := fs.String("from", "", "only sessions created at or after this time: YYYY-MM-DD (UTC) or RFC 3339")
	until := fs.String("until", "", "only sessions created before this time: YYYY-MM-DD (UTC) or RFC 3339")
	yes := fs.Bool("yes", false, "delete; without it, show what would be deleted")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 0 {
		return fail(ExitUsage, "sessions delete takes flags only")
	}
	if *listener == "" && *from == "" && *until == "" {
		return fail(ExitUsage, "sessions delete needs --listener, --from or --until")
	}
	fromTime, err := sessionTime("--from", *from)
	if err != nil {
		return err
	}
	untilTime, err := sessionTime("--until", *until)
	if err != nil {
		return err
	}
	p, err := a.requirePresence(*presence)
	if err != nil {
		return err
	}
	body := map[string]any{"listener_id": *listener, "from": fromTime, "until": untilTime, "delete": *yes}
	var raw json.RawMessage
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/sessions/delete"
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, path, body, &raw); err != nil {
		return err
	}
	var res sessionDeleteResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return fail(ExitFailure, "the delete result is not valid JSON")
	}
	return a.emit(raw, res.text())
}

// sessionTime turns a YYYY-MM-DD (UTC midnight) or RFC 3339 flag value into
// RFC 3339; empty stays empty.
func sessionTime(flag, v string) (string, error) {
	if v == "" {
		return "", nil
	}
	if t, err := time.Parse(time.DateOnly, v); err == nil {
		return t.UTC().Format(time.RFC3339), nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.Format(time.RFC3339), nil
	}
	return "", fail(ExitUsage, "%s must be YYYY-MM-DD or RFC 3339, not %q", flag, v)
}

type sessionDeleteResult struct {
	Presence string `json:"presence"`
	DryRun   bool   `json:"dry_run"`
	Sessions []struct {
		ID               string  `json:"id"`
		ListenerID       string  `json:"listener_id"`
		CreatedAt        string  `json:"created_at"`
		UserTurns        int     `json:"user_turns"`
		ContentDeletedAt *string `json:"content_deleted_at"`
	} `json:"sessions"`
	Live []struct {
		ID string `json:"id"`
	} `json:"live"`
	Listeners []struct {
		ListenerID        string `json:"listener_id"`
		Folder            string `json:"folder"`
		RemainingSessions int    `json:"remaining_sessions"`
		Deleted           bool   `json:"deleted"`
	} `json:"listeners"`
	Turns         int `json:"turns"`
	Traces        int `json:"traces"`
	Conversations int `json:"conversations"`
	Pages         int `json:"pages"`
	LogEntries    int `json:"log_entries"`
	Files         int `json:"files"`
}

func (r sessionDeleteResult) text() string {
	var b strings.Builder
	verb := "deleted"
	if r.DryRun {
		verb = "would delete"
	}
	fmt.Fprintf(&b, "%s: %s the content of %d sessions\n", r.Presence, verb, len(r.Sessions))
	for _, s := range r.Sessions {
		fmt.Fprintf(&b, "  %s  %s  %s  %d turns", s.ID, s.CreatedAt, s.ListenerID, s.UserTurns)
		if s.ContentDeletedAt != nil {
			fmt.Fprintf(&b, "  (already deleted %s)", *s.ContentDeletedAt)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "rows: %d turns, %d traces, %d transcript rows, %d memorome pages, %d log entries; %d files\n",
		r.Turns, r.Traces, r.Conversations, r.Pages, r.LogEntries, r.Files)
	gone := "deleted"
	if r.DryRun {
		gone = "would be deleted"
	}
	for _, l := range r.Listeners {
		if l.Deleted {
			fmt.Fprintf(&b, "listener %s: memory folder %s %s\n", l.ListenerID, l.Folder, gone)
		} else {
			fmt.Fprintf(&b, "listener %s: memory folder %s kept, %d of its sessions remain; delete them too (--listener %s) to remove it\n",
				l.ListenerID, l.Folder, l.RemainingSessions, l.ListenerID)
		}
	}
	if len(r.Live) > 0 {
		fmt.Fprintf(&b, "%d live sessions left alone; run again after they end\n", len(r.Live))
	}
	b.WriteString("session rows keep their counts (turns, minutes, tokens)\n")
	if r.DryRun {
		b.WriteString("dry run: add --yes to delete\n")
	}
	return b.String()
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
