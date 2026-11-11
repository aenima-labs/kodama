package kdctl

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (a *app) evals(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "evals requires run or compare")
	}
	switch args[0] {
	case "run":
		return a.evalsRun(args[1:])
	case "compare":
		return a.evalsCompare(args[1:])
	default:
		return fail(ExitUsage, "unknown evals command %q", args[0])
	}
}

func (a *app) evalsRun(args []string) error {
	fs := a.flags("evals run")
	slug := fs.String("presence", "", "presence slug")
	pack := fs.String("pack", "", "pack id")
	model := fs.String("model", "", "judge model override, provider:model")
	simulator := fs.String("simulator-model", "", "simulator model override, provider:model")
	settingsID := fs.String("settings", "", "settings id (default: the active row)")
	cases := fs.String("case", "", "comma-separated case ids to run (default: every case)")
	timeout := fs.Duration("timeout", 30*time.Minute, "how long to wait for the run")
	allowSensitive := fs.Bool("allow-sensitive-data", false, "acknowledge that the run sends this presence's memorome and turns to the eval models (the platform's checkbox)")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if *pack == "" {
		return fail(ExitUsage, "evals run requires --pack")
	}
	if !*allowSensitive {
		return fail(ExitUsage, "evals run sends the presence's data to the eval models; pass --allow-sensitive-data to acknowledge it")
	}
	p, err := a.requirePresence(*slug)
	if err != nil {
		return err
	}
	// The platform pins a run to the pack version and digest it was started from.
	var index struct {
		Version string `json:"version"`
		Digest  string `json:"digest"`
	}
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/pack?pack_id="+url.QueryEscape(*pack), nil, &index); err != nil {
		return err
	}
	if index.Version == "" || index.Digest == "" {
		return fail(ExitFailure, "pack %s has no version or digest in the catalog", *pack)
	}
	body := map[string]any{
		"presence_id":          p.ID,
		"pack_id":              *pack,
		"pack_version":         index.Version,
		"pack_digest":          index.Digest,
		"allow_sensitive_data": true,
	}
	if *model != "" {
		body["judge_model"] = *model
	}
	if *simulator != "" {
		body["simulator_model"] = *simulator
	}
	if *settingsID != "" {
		body["settings_id"] = *settingsID
	}
	if ids := splitCaseIDs(*cases); len(ids) > 0 {
		body["case_ids"] = ids
	}
	var created evalRun
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/eval-runs", body, &created); err != nil {
		return err
	}
	if created.ID == "" {
		return fail(ExitFailure, "eval run did not return an id")
	}
	deadline := time.Now().Add(*timeout)
	var view evalRunView
	for {
		view = evalRunView{}
		path := "/v1/admin/eval-runs/" + url.PathEscape(created.ID)
		if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &view); err != nil {
			return err
		}
		if terminalEval(view.Run.Status) {
			break
		}
		if time.Now().After(deadline) {
			return fail(ExitFailure, "eval run %s timed out (%s)", created.ID, view.Run.Status)
		}
		select {
		case <-a.ctx.Done():
			return fail(ExitFailure, "interrupted")
		case <-time.After(2 * time.Second):
		}
	}
	rules := rulesOf(view.Cases)
	out := struct {
		evalRunView
		Rules []ruleStat `json:"rules"`
	}{evalRunView: view, Rules: rules}
	var b strings.Builder
	for _, rule := range rules {
		fmt.Fprintf(&b, "%s  %d/%d\n", rule.Rule, rule.NPass, rule.NCases)
	}
	fmt.Fprintf(&b, "run %s %s %d/%d\n", view.Run.ID, view.Run.Status, view.Run.NPass, view.Run.NCases)
	if err := a.emit(out, b.String()); err != nil {
		return err
	}
	switch view.Run.Status {
	case "passed":
		return nil
	default:
		if view.Run.Error != "" {
			return fail(ExitFailure, "eval run %s %s: %s", view.Run.ID, view.Run.Status, view.Run.Error)
		}
		return fail(ExitFailure, "eval run %s %s", view.Run.ID, view.Run.Status)
	}
}

func (a *app) evalsCompare(args []string) error {
	fs := a.flags("evals compare")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 2 {
		return fail(ExitUsage, "evals compare requires two run ids")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	var cmp evalCompare
	path := "/v1/admin/eval-runs/compare?a=" + url.QueryEscape(fs.Arg(0)) + "&b=" + url.QueryEscape(fs.Arg(1))
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &cmp); err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "fixed %d  regressed %d  same %d  only_a %d  only_b %d\n",
		cmp.Summary.Fixed, cmp.Summary.Regressed, cmp.Summary.Same, cmp.Summary.OnlyA, cmp.Summary.OnlyB)
	for _, c := range cmp.Cases {
		if c.Change == "fixed" || c.Change == "regressed" {
			fmt.Fprintf(&b, "%s  %s\n", c.Change, c.CaseID)
		}
	}
	return a.emit(cmp, b.String())
}

func terminalEval(status string) bool {
	switch status {
	case "passed", "failed", "error", "canceled":
		return true
	default:
		return false
	}
}

type evalRun struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	NPass  int    `json:"n_pass"`
	NCases int    `json:"n_cases"`
	Error  string `json:"error"`
}

type evalCase struct {
	CaseID string `json:"case_id"`
	Passed bool   `json:"passed"`
}

type evalRunView struct {
	Run   evalRun    `json:"run"`
	Cases []evalCase `json:"cases"`
}

type ruleStat struct {
	Rule   string `json:"rule"`
	NPass  int    `json:"n_pass"`
	NCases int    `json:"n_cases"`
}

func rulesOf(cases []evalCase) []ruleStat {
	var order []string
	by := map[string]*ruleStat{}
	for _, c := range cases {
		rule, _, _ := strings.Cut(c.CaseID, "/")
		if rule == "" {
			rule = c.CaseID
		}
		st, ok := by[rule]
		if !ok {
			st = &ruleStat{Rule: rule}
			by[rule] = st
			order = append(order, rule)
		}
		st.NCases++
		if c.Passed {
			st.NPass++
		}
	}
	out := make([]ruleStat, 0, len(order))
	for _, rule := range order {
		out = append(out, *by[rule])
	}
	return out
}

type evalCompare struct {
	Summary struct {
		Fixed     int `json:"fixed"`
		Regressed int `json:"regressed"`
		Same      int `json:"same"`
		OnlyA     int `json:"only_a"`
		OnlyB     int `json:"only_b"`
	} `json:"summary"`
	Cases []struct {
		CaseID string `json:"case_id"`
		Change string `json:"change"`
	} `json:"cases"`
}

// splitCaseIDs reads --case "a/1,b/2" into case ids, dropping blanks.
func splitCaseIDs(raw string) []string {
	var ids []string
	for _, id := range strings.Split(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
