package catalog

import (
	"context"
	"fmt"
	"time"
)

// EvalTrendPoint is one finished run.
type EvalTrendPoint struct {
	RunID     string    `json:"run_id"`
	PackID    string    `json:"pack_id"`
	Status    string    `json:"status"`
	NPass     int       `json:"n_pass"`
	NCases    int       `json:"n_cases"`
	CreatedAt time.Time `json:"created_at"`
}

// EvalPackStat is the latest finished run for one pack.
type EvalPackStat struct {
	PackID string `json:"pack_id"`
	Status string `json:"status"`
	NPass  int    `json:"n_pass"`
	NCases int    `json:"n_cases"`
	RunID  string `json:"run_id"`
}

// EvalRuleStat is pass/fail counts for one rule (the part of case_id before '/').
type EvalRuleStat struct {
	Rule   string `json:"rule"`
	NPass  int    `json:"n_pass"`
	NCases int    `json:"n_cases"`
}

// EvalFlakyCase is a case that has both passed and failed for this presence.
type EvalFlakyCase struct {
	CaseID string `json:"case_id"`
	NPass  int    `json:"n_pass"`
	NFail  int    `json:"n_fail"`
}

// EvalStats is the results summary for one presence.
type EvalStats struct {
	Trend []EvalTrendPoint `json:"trend"`
	Packs []EvalPackStat   `json:"packs"`
	Rules []EvalRuleStat   `json:"rules"`
	Flaky []EvalFlakyCase  `json:"flaky"`
}

// PresenceEvalStats aggregates finished runs and their cases.
func (s *Store) PresenceEvalStats(ctx context.Context, presenceID string) (EvalStats, error) {
	out := EvalStats{
		Trend: []EvalTrendPoint{},
		Packs: []EvalPackStat{},
		Rules: []EvalRuleStat{},
		Flaky: []EvalFlakyCase{},
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, pack_id, status, n_pass, n_cases, created_at
		FROM eval_runs WHERE presence_id = $1 AND status IN ('passed','failed')
		ORDER BY created_at DESC LIMIT 30`, presenceID)
	if err != nil {
		return out, fmt.Errorf("catalog: eval trend: %w", err)
	}
	defer rows.Close()
	seenPack := map[string]bool{}
	for rows.Next() {
		var p EvalTrendPoint
		if err := rows.Scan(&p.RunID, &p.PackID, &p.Status, &p.NPass, &p.NCases, &p.CreatedAt); err != nil {
			return out, err
		}
		out.Trend = append(out.Trend, p)
		if !seenPack[p.PackID] {
			seenPack[p.PackID] = true
			out.Packs = append(out.Packs, EvalPackStat{
				PackID: p.PackID, Status: p.Status, NPass: p.NPass, NCases: p.NCases, RunID: p.RunID,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	ruleRows, err := s.db.QueryContext(ctx, `
		SELECT split_part(c.case_id, '/', 1) AS rule,
		       COUNT(*) FILTER (WHERE c.passed) AS n_pass,
		       COUNT(*) AS n_cases
		FROM eval_run_cases c
		JOIN eval_runs r ON r.id = c.run_id
		WHERE r.presence_id = $1
		GROUP BY rule
		ORDER BY rule`, presenceID)
	if err != nil {
		return out, fmt.Errorf("catalog: eval rules: %w", err)
	}
	defer ruleRows.Close()
	for ruleRows.Next() {
		var rule EvalRuleStat
		if err := ruleRows.Scan(&rule.Rule, &rule.NPass, &rule.NCases); err != nil {
			return out, err
		}
		out.Rules = append(out.Rules, rule)
	}
	if err := ruleRows.Err(); err != nil {
		return out, err
	}

	flaky, err := s.db.QueryContext(ctx, `
		SELECT c.case_id,
		       COUNT(*) FILTER (WHERE c.passed) AS n_pass,
		       COUNT(*) FILTER (WHERE NOT c.passed) AS n_fail
		FROM eval_run_cases c
		JOIN eval_runs r ON r.id = c.run_id
		WHERE r.presence_id = $1
		GROUP BY c.case_id
		HAVING COUNT(*) FILTER (WHERE c.passed) > 0
		   AND COUNT(*) FILTER (WHERE NOT c.passed) > 0
		ORDER BY n_fail DESC, c.case_id
		LIMIT 20`, presenceID)
	if err != nil {
		return out, fmt.Errorf("catalog: eval flaky: %w", err)
	}
	defer flaky.Close()
	for flaky.Next() {
		var c EvalFlakyCase
		if err := flaky.Scan(&c.CaseID, &c.NPass, &c.NFail); err != nil {
			return out, err
		}
		out.Flaky = append(out.Flaky, c)
	}
	return out, flaky.Err()
}
