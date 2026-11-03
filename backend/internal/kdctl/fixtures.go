package kdctl

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// fixtureResult mirrors kodama-api's POST .../fixtures/{name} response,
// relayed by the platform.
type fixtureResult struct {
	Slug        string            `json:"slug"`
	PresenceID  string            `json:"presence_id"`
	Fixture     string            `json:"fixture"`
	DisplayName string            `json:"display_name"`
	Status      string            `json:"status"`
	Facts       map[string]string `json:"facts"`
	Responses   int               `json:"responses"`
	Onboarding  struct {
		Complete bool `json:"complete"`
	} `json:"onboarding"`
}

// fixtures resets a presence to a known-good state kept in the repo
// (onboarding/fixtures/<name>.yaml). Applying overwrites what is there, so
// it is also the repair after a demo changed the presence.
func (a *app) fixtures(args []string) error {
	if len(args) == 0 || args[0] != "apply" {
		return fail(ExitUsage, "fixtures requires apply")
	}
	fs := a.flags("fixtures apply")
	presence := fs.String("presence", "", "presence slug")
	// Accept the fixture name before or after the flags.
	rest := args[1:]
	name := ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		name, rest = rest[0], rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if name == "" && fs.NArg() == 1 {
		name = fs.Arg(0)
	} else if fs.NArg() != 0 {
		return fail(ExitUsage, "fixtures apply takes one fixture name")
	}
	if name == "" {
		return fail(ExitUsage, "fixtures apply requires a fixture name, for example: fixtures apply demo --presence donor-aino")
	}
	p, err := a.requirePresence(*presence)
	if err != nil {
		return err
	}
	var res fixtureResult
	path := "/v1/admin/presences/" + url.PathEscape(p.ID) + "/fixtures/" + url.PathEscape(name)
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, path, nil, &res); err != nil {
		return err
	}
	onboarding := "in progress"
	if res.Onboarding.Complete {
		onboarding = "complete"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "applied %s to %s\n", name, p.Slug)
	fmt.Fprintf(&b, "display name  %s (was %s)\n", res.DisplayName, p.DisplayName)
	if res.Status != "" {
		fmt.Fprintf(&b, "status        %s\n", res.Status)
	}
	fmt.Fprintf(&b, "onboarding    %s, %d self-portrait answers\n", onboarding, res.Responses)
	keys := make([]string, 0, len(res.Facts))
	for k := range res.Facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "  %s = %s\n", k, res.Facts[k])
	}
	return a.emit(res, b.String())
}
