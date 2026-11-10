package kdctl

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type settingsRow struct {
	ID         string          `json:"id"`
	PresenceID string          `json:"presence_id"`
	Document   json.RawMessage `json:"document"`
	CreatedBy  string          `json:"created_by"`
	CreatedAt  time.Time       `json:"created_at"`
	FrozenAt   *time.Time      `json:"frozen_at,omitempty"`
	Active     bool            `json:"active"`
}

func (a *app) settings(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "settings requires list, show, clone, set, diff, or deploy")
	}
	switch args[0] {
	case "list":
		return a.settingsList(args[1:])
	case "show":
		return a.settingsShow(args[1:])
	case "clone":
		return a.settingsClone(args[1:])
	case "set":
		return a.settingsSet(args[1:])
	case "diff":
		return a.settingsDiff(args[1:])
	case "deploy":
		return a.settingsDeploy(args[1:])
	default:
		return fail(ExitUsage, "unknown settings command %q", args[0])
	}
}

func (a *app) settingsList(args []string) error {
	fs := a.flags("settings list")
	slug := fs.String("presence", "", "presence slug")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	_, rows, err := a.loadSettings(*slug)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "%s  %s  %s\n", row.ID, rowMarks(row), row.CreatedAt.UTC().Format(time.RFC3339))
	}
	return a.emit(map[string]any{"settings": rows}, b.String())
}

func (a *app) settingsShow(args []string) error {
	fs := a.flags("settings show")
	slug := fs.String("presence", "", "presence slug")
	id := fs.String("id", "", "settings id (default: the active row)")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	_, rows, err := a.loadSettings(*slug)
	if err != nil {
		return err
	}
	row, err := pickSettings(rows, *id, true)
	if err != nil {
		return err
	}
	doc, err := documentMap(row.Document)
	if err != nil {
		return fail(ExitFailure, "settings document is not an object")
	}
	text, err := prettyJSON(doc)
	if err != nil {
		return err
	}
	return a.emit(row, text)
}

func (a *app) settingsClone(args []string) error {
	fs := a.flags("settings clone")
	slug := fs.String("presence", "", "presence slug")
	from := fs.String("from", "", "copy another presence's deployed settings (its slug)")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	p, rows, err := a.loadSettings(*slug)
	if err != nil {
		return err
	}
	if *from != "" {
		if fs.NArg() > 0 {
			return fail(ExitUsage, "settings clone --from takes no settings id")
		}
		return a.settingsCloneFrom(p, *from)
	}
	source := ""
	if fs.NArg() > 1 {
		return fail(ExitUsage, "settings clone takes at most one settings id")
	}
	if fs.NArg() == 1 {
		source = fs.Arg(0)
	} else {
		active, ok := findActive(rows)
		if !ok {
			return fail(ExitFailure, "%s has no deployed settings to clone", p.Slug)
		}
		source = active.ID
	}
	var created settingsRow
	body := map[string]string{"clone_id": source}
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/settings"
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, path, body, &created); err != nil {
		return err
	}
	return a.emit(created, created.ID)
}

// settingsCloneFrom starts a draft on p from another presence's deployed
// document, e.g. a demo copy that has no settings of its own yet. The platform
// only clones rows of the same presence, so the document goes over whole.
func (a *app) settingsCloneFrom(p presence, fromSlug string) error {
	src, rows, err := a.loadSettings(fromSlug)
	if err != nil {
		return err
	}
	active, ok := findActive(rows)
	if !ok {
		return fail(ExitFailure, "%s has no deployed settings to clone", src.Slug)
	}
	var created settingsRow
	body := map[string]json.RawMessage{"document": active.Document}
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/settings"
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, path, body, &created); err != nil {
		return err
	}
	return a.emit(created, created.ID)
}

func (a *app) settingsSet(args []string) error {
	fs := a.flags("settings set")
	slug := fs.String("presence", "", "presence slug")
	id := fs.String("id", "", "draft settings id (default: the newest unfrozen draft)")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	p, rows, err := a.loadSettings(*slug)
	if err != nil {
		return err
	}
	var row settingsRow
	if *id != "" {
		row, err = pickSettings(rows, *id, false)
	} else {
		var ok bool
		row, ok = newestDraft(rows)
		if !ok {
			err = fail(ExitFailure, "no unfrozen draft for %s; run settings clone", p.Slug)
		}
	}
	if err != nil {
		return err
	}
	doc, err := documentMap(row.Document)
	if err != nil {
		return fail(ExitFailure, "settings document is not an object")
	}
	if err := applyKeys(doc, fs.Args()); err != nil {
		return err
	}
	var updated settingsRow
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/settings/" + url.PathEscape(row.ID)
	if err := a.client.JSON(a.ctx, http.MethodPatch, a.client.Platform, path, map[string]any{"document": doc}, &updated); err != nil {
		return err
	}
	return a.emit(updated, updated.ID)
}

func (a *app) settingsDiff(args []string) error {
	fs := a.flags("settings diff")
	slug := fs.String("presence", "", "presence slug")
	fromID := fs.String("from", "", "settings id (default: the active row)")
	toID := fs.String("to", "", "settings id (default: the newest unfrozen draft)")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	p, rows, err := a.loadSettings(*slug)
	if err != nil {
		return err
	}
	from, err := pickSettings(rows, *fromID, true)
	if err != nil {
		return err
	}
	var to settingsRow
	if *toID != "" {
		to, err = pickSettings(rows, *toID, false)
	} else {
		var ok bool
		to, ok = newestDraft(rows)
		if !ok {
			err = fail(ExitFailure, "no unfrozen draft for %s", p.Slug)
		}
	}
	if err != nil {
		return err
	}
	fromDoc, err := documentMap(from.Document)
	if err != nil {
		return fail(ExitFailure, "settings document is not an object")
	}
	toDoc, err := documentMap(to.Document)
	if err != nil {
		return fail(ExitFailure, "settings document is not an object")
	}
	fromText, err := prettyJSON(fromDoc)
	if err != nil {
		return err
	}
	toText, err := prettyJSON(toDoc)
	if err != nil {
		return err
	}
	diff := unifiedDiff(from.ID, to.ID, fromText, toText)
	return a.emit(map[string]string{"from": from.ID, "to": to.ID, "diff": diff}, diff)
}

func (a *app) settingsDeploy(args []string) error {
	fs := a.flags("settings deploy")
	slug := fs.String("presence", "", "presence slug")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 1 {
		return fail(ExitUsage, "settings deploy requires a settings id")
	}
	p, err := a.requirePresence(*slug)
	if err != nil {
		return err
	}
	id := fs.Arg(0)
	var row settingsRow
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/settings/" + url.PathEscape(id) + "/deploy"
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, path, map[string]any{}, &row); err != nil {
		return err
	}
	if row.ID == "" {
		row.ID = id
	}
	return a.emit(row, row.ID)
}

func (a *app) loadSettings(slug string) (presence, []settingsRow, error) {
	p, err := a.requirePresence(slug)
	if err != nil {
		return presence{}, nil, err
	}
	var body struct {
		Settings []settingsRow `json:"settings"`
	}
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/settings"
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &body); err != nil {
		return presence{}, nil, err
	}
	return p, body.Settings, nil
}

func pickSettings(rows []settingsRow, id string, wantActive bool) (settingsRow, error) {
	if id == "" && wantActive {
		row, ok := findActive(rows)
		if !ok {
			return settingsRow{}, fail(ExitNotFound, "no active settings")
		}
		return row, nil
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return settingsRow{}, fail(ExitNotFound, "settings %q not found", id)
}

func findActive(rows []settingsRow) (settingsRow, bool) {
	for _, row := range rows {
		if row.Active {
			return row, true
		}
	}
	return settingsRow{}, false
}

func newestDraft(rows []settingsRow) (settingsRow, bool) {
	var best settingsRow
	found := false
	for _, row := range rows {
		if row.FrozenAt != nil || row.Active {
			continue
		}
		if !found || row.CreatedAt.After(best.CreatedAt) {
			best = row
			found = true
		}
	}
	return best, found
}

func rowMarks(row settingsRow) string {
	var marks []string
	if row.Active {
		marks = append(marks, "active")
	}
	if row.FrozenAt != nil {
		marks = append(marks, "frozen")
	}
	if len(marks) == 0 {
		return "draft"
	}
	return strings.Join(marks, ",")
}
