package kdctl

import (
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (a *app) presences(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "presences requires list, get, set, or rename")
	}
	switch args[0] {
	case "list":
		fs := a.flags("presences list")
		kind := fs.String("kind", "real", "real, eval, or all")
		if err := fs.Parse(args[1:]); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		if err := a.signedIn(); err != nil {
			return err
		}
		var list []presence
		path := "/v1/admin/presences?kind=" + url.QueryEscape(*kind)
		if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &list); err != nil {
			return err
		}
		var b strings.Builder
		for _, p := range list {
			fmt.Fprintf(&b, "%s  %s  %s  %s\n", p.Slug, p.Status, p.DisplayName, p.ID)
		}
		return a.emit(list, b.String())
	case "get":
		fs := a.flags("presences get")
		if err := fs.Parse(args[1:]); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		if fs.NArg() != 1 {
			return fail(ExitUsage, "presences get requires a slug")
		}
		if err := a.signedIn(); err != nil {
			return err
		}
		p, err := a.presenceBySlug(fs.Arg(0))
		if err != nil {
			return err
		}
		text := fmt.Sprintf("%s  %s  %s\n%s\nactive settings %s\n", p.Slug, p.Status, p.DisplayName, p.ID, p.ActiveSettingsID)
		return a.emit(p, text)
	case "set":
		fs := a.flags("presences set")
		name := fs.String("display-name", "", "new display name")
		rest := args[1:]
		slug := ""
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			slug, rest = rest[0], rest[1:]
		}
		if err := fs.Parse(rest); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		if slug == "" && fs.NArg() == 1 {
			slug = fs.Arg(0)
		} else if fs.NArg() != 0 {
			return fail(ExitUsage, "presences set takes one slug")
		}
		if slug == "" || strings.TrimSpace(*name) == "" {
			return fail(ExitUsage, "presences set requires a slug and --display-name")
		}
		if err := a.signedIn(); err != nil {
			return err
		}
		p, err := a.presenceBySlug(slug)
		if err != nil {
			return err
		}
		var updated presence
		body := map[string]string{"display_name": strings.TrimSpace(*name)}
		if err := a.client.JSON(a.ctx, http.MethodPatch, a.client.Platform, "/v1/admin/presences/"+url.PathEscape(p.ID), body, &updated); err != nil {
			return err
		}
		text := fmt.Sprintf("%s  %s  %s (was %s)\n", updated.Slug, updated.Status, updated.DisplayName, p.DisplayName)
		return a.emit(updated, text)
	case "rename":
		fs := a.flags("presences rename")
		if err := fs.Parse(args[1:]); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		if fs.NArg() != 2 {
			return fail(ExitUsage, "presences rename requires the current slug and the new slug")
		}
		if err := a.signedIn(); err != nil {
			return err
		}
		p, err := a.presenceBySlug(fs.Arg(0))
		if err != nil {
			return err
		}
		var renamed presence
		body := map[string]string{"slug": fs.Arg(1)}
		if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/presences/"+url.PathEscape(p.ID)+"/rename", body, &renamed); err != nil {
			return err
		}
		text := fmt.Sprintf("%s  %s  %s (was %s; the old memorome folder stays as a backup)\n", renamed.Slug, renamed.Status, renamed.DisplayName, p.Slug)
		return a.emit(renamed, text)
	default:
		return fail(ExitUsage, "unknown presences command %q", args[0])
	}
}

func (a *app) listeners(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "listeners requires add, list, or revoke")
	}
	switch args[0] {
	case "list":
		fs := a.flags("listeners list")
		presence := fs.String("presence", "", "presence slug")
		if err := fs.Parse(args[1:]); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		p, err := a.requirePresence(*presence)
		if err != nil {
			return err
		}
		var list []listener
		if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/presences/"+url.PathEscape(p.ID)+"/listeners", nil, &list); err != nil {
			return err
		}
		var b strings.Builder
		for _, l := range list {
			fmt.Fprintf(&b, "%s  %s  %s\n", l.ID, l.DisplayName, l.Relationship)
		}
		return a.emit(list, b.String())
	case "add":
		fs := a.flags("listeners add")
		presence := fs.String("presence", "", "presence slug")
		name := fs.String("name", "", "display name")
		rel := fs.String("relationship", "", "relationship to the donor")
		if err := fs.Parse(args[1:]); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		if *name == "" {
			return fail(ExitUsage, "listeners add requires --name")
		}
		p, err := a.requirePresence(*presence)
		if err != nil {
			return err
		}
		var created listener
		body := map[string]string{"display_name": *name, "relationship": *rel}
		if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/presences/"+url.PathEscape(p.ID)+"/listeners", body, &created); err != nil {
			return err
		}
		return a.emit(created, created.ID)
	case "revoke":
		return a.revoke("listeners revoke", "/v1/admin/listeners/", args[1:])
	default:
		return fail(ExitUsage, "unknown listeners command %q", args[0])
	}
}

func (a *app) invites(args []string) error {
	if len(args) == 0 || args[0] != "mint" {
		return fail(ExitUsage, "invites requires mint")
	}
	fs := a.flags("invites mint")
	presence := fs.String("presence", "", "presence slug")
	listenerID := fs.String("listener", "", "listener id")
	email := fs.String("email", "", "also email the link to this address")
	note := fs.String("note", "", "personal note shown in the email (with --email)")
	if err := fs.Parse(args[1:]); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if *listenerID == "" {
		return fail(ExitUsage, "invites mint requires --listener")
	}
	if *note != "" && *email == "" {
		return fail(ExitUsage, "--note needs --email")
	}
	p, err := a.requirePresence(*presence)
	if err != nil {
		return err
	}
	var view inviteView
	body := map[string]string{"role": "listener", "listener_id": *listenerID}
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/presences/"+url.PathEscape(p.ID)+"/invites", body, &view); err != nil {
		return err
	}
	text := view.EnrollURL
	if text == "" {
		text = view.Code
	}
	if *email != "" {
		// The link exists even if the email fails; print it so it can be
		// handed over another way.
		emailBody := map[string]string{"to": *email, "note": *note}
		if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/invites/"+url.PathEscape(view.ID)+"/email", emailBody, &view); err != nil {
			fmt.Fprintln(a.io.Err, "link created but not emailed:", text)
			return err
		}
		text += "\nemailed to " + view.Email
	}
	return a.emit(view, text)
}

func (a *app) passkeys(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "passkeys requires list, revoke, or admin")
	}
	switch args[0] {
	case "list":
		fs := a.flags("passkeys list")
		presence := fs.String("presence", "", "presence slug")
		if err := fs.Parse(args[1:]); err != nil {
			return &ExitError{Code: ExitUsage}
		}
		p, err := a.requirePresence(*presence)
		if err != nil {
			return err
		}
		var list []passkey
		if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/presences/"+url.PathEscape(p.ID)+"/passkeys", nil, &list); err != nil {
			return err
		}
		var b strings.Builder
		for _, k := range list {
			fmt.Fprintf(&b, "%s  %s%s  %s%s\n", k.ID, k.Role, adminMark(k.Admin), k.Label, passkeyState(k))
		}
		return a.emit(list, b.String())
	case "revoke":
		return a.revoke("passkeys revoke", "/v1/admin/passkeys/", args[1:])
	case "admin":
		return a.passkeyAdmin(args[1:])
	default:
		return fail(ExitUsage, "unknown passkeys command %q", args[0])
	}
}

// passkeyAdmin turns a passkey's admin flag on or off. An admin passkey
// opens every presence, and its app shows the presence picker after unlock.
func (a *app) passkeyAdmin(args []string) error {
	fs := a.flags("passkeys admin")
	on := fs.Bool("on", false, "make the passkey admin")
	off := fs.Bool("off", false, "make the passkey not admin")
	if err := fs.Parse(interspersed(fs, args)); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 1 || *on == *off {
		return fail(ExitUsage, "passkeys admin requires an id and one of --on or --off")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	var updated passkey
	body := map[string]bool{"admin": *on}
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/passkeys/"+url.PathEscape(fs.Arg(0))+"/admin", body, &updated); err != nil {
		return err
	}
	text := fmt.Sprintf("%s  %s%s  %s", updated.ID, updated.Role, adminMark(updated.Admin), updated.Label)
	return a.emit(updated, text)
}

// passkeyState says when a passkey was made and last used, or that it is
// revoked: the platform lists revoked passkeys too.
func passkeyState(k passkey) string {
	if k.RevokedAt != nil {
		return "  (revoked " + day(*k.RevokedAt) + ")"
	}
	out := ""
	if k.CreatedAt != "" {
		out += "  created " + day(k.CreatedAt)
	}
	if k.LastUsedAt != nil {
		out += ", last used " + day(*k.LastUsedAt)
	}
	return out
}

func day(ts string) string {
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

func adminMark(admin bool) string {
	if admin {
		return "  admin"
	}
	return ""
}

// interspersed moves flags after the first positional argument to the front,
// so `admin <id> --on` parses like `admin --on <id>`.
func interspersed(fs *flag.FlagSet, args []string) []string {
	var flags, rest []string
	for _, arg := range args {
		name := strings.TrimLeft(strings.SplitN(arg, "=", 2)[0], "-")
		if strings.HasPrefix(arg, "-") && fs.Lookup(name) != nil {
			flags = append(flags, arg)
		} else {
			rest = append(rest, arg)
		}
	}
	return append(flags, rest...)
}

func (a *app) requirePresence(slug string) (presence, error) {
	if slug == "" {
		return presence{}, fail(ExitUsage, "--presence is required")
	}
	if err := a.signedIn(); err != nil {
		return presence{}, err
	}
	return a.presenceBySlug(slug)
}

func (a *app) revoke(name, prefix string, args []string) error {
	fs := a.flags(name)
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 1 {
		return fail(ExitUsage, "%s requires an id", name)
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	id := fs.Arg(0)
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, prefix+url.PathEscape(id)+"/revoke", nil, nil); err != nil {
		return err
	}
	return a.emit(map[string]string{"revoked": id}, "revoked "+id)
}

type listener struct {
	ID           string `json:"id"`
	DisplayName  string `json:"display_name"`
	Relationship string `json:"relationship"`
}

type inviteView struct {
	ID        string  `json:"id"`
	Code      string  `json:"code"`
	EnrollURL string  `json:"enroll_url"`
	Role      string  `json:"role"`
	Email     string  `json:"email,omitempty"`
	EmailedAt *string `json:"emailed_at,omitempty"`
}

type passkey struct {
	ID         string  `json:"id"`
	Role       string  `json:"role"`
	Label      string  `json:"label"`
	Admin      bool    `json:"admin"`
	CreatedAt  string  `json:"created_at,omitempty"`
	LastUsedAt *string `json:"last_used_at,omitempty"`
	RevokedAt  *string `json:"revoked_at,omitempty"`
}
