package kdctl

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aenimalabs/kodama/internal/model/provider"
)

// settingKeys are the friendly names an operator types. The stored document
// uses models.realtime for the voice LLM. Embeddings are not in the document.
var settingKeys = map[string][]string{
	"llm.provider":       {"models", "realtime", "provider"},
	"llm.model":          {"models", "realtime", "model"},
	"stt.provider":       {"models", "stt", "provider"},
	"stt.model":          {"models", "stt", "model"},
	"stt.language":       {"models", "stt", "language"},
	"tts.provider":       {"models", "tts", "provider"},
	"tts.model":          {"models", "tts", "model"},
	"tts.voice":          {"models", "tts", "voice"},
	"voice":              {"models", "tts", "voice"},
	"memorizer.provider": {"models", "memorizer", "provider"},
	"memorizer.model":    {"models", "memorizer", "model"},
	// recall_reader.* is recall level 2's reader model (models.recall_reader).
	"recall_reader.provider": {"models", "recall_reader", "provider"},
	"recall_reader.model":    {"models", "recall_reader", "model"},
	// recall_reader.temperature=T is the reader's sampling temperature;
	// 0 leaves it to the provider. A model with a fixed temperature (Claude
	// Haiku 4.5, GPT-5.6 Luna) does not take it.
	"recall_reader.temperature": {"models", "recall_reader", "temperature"},
	// listener.memory=session makes every listener session a first meeting
	// (a shared demo sign-in); remember is the default.
	"listener.memory": {"models", "listener_memory"},
	// fillers=off|light|normal|heavy is how much Kodama says while a reply
	// is prepared; fillers.after_ms=N is the wait before the first one.
	"fillers":          {"models", "fillers", "level"},
	"fillers.after_ms": {"models", "fillers", "after_ms"},
	// recall=tool|wait|background|both is where memorome recall sits on a
	// listener's reply path (provider.RecallSettings). recall.tool=on|off
	// offers or withholds the memorome lookup tools; unset follows the mode.
	// recall.neighbors=on adds memorome_neighbors to them; unset is off.
	"recall":                  {"models", "recall", "mode"},
	"recall.tool":             {"models", "recall", "tool"},
	"recall.neighbors":        {"models", "recall", "neighbors"},
	"recall.wait_level":       {"models", "recall", "wait_level"},
	"recall.background_level": {"models", "recall", "background_level"},
	"recall.top_k":            {"models", "recall", "top_k"},
	"recall.max_turn_lag":     {"models", "recall", "max_turn_lag"},
	// memorizer.jobs=off keeps the presence's sessions away from the
	// memorizer during an evaluation run.
	"memorizer.jobs": {"models", "memorizer_jobs"},
	// prompts.<name>=N pins a stored prompt version (GET /v1/admin/prompts).
	"prompts.friend":         {"prompts", "friend"},
	"prompts.interviewer":    {"prompts", "interviewer"},
	"prompts.schema_default": {"prompts", "schema_default"},
	"prompts.recall_reader":  {"prompts", "recall_reader"},
}

// settingInts are keys whose value is a positive integer in the document.
var settingInts = map[string]bool{
	"fillers.after_ms":       true,
	"prompts.friend":         true,
	"prompts.interviewer":    true,
	"prompts.schema_default": true,
	"prompts.recall_reader":  true,
}

// settingCounts are keys whose value is a whole number, zero included.
var settingCounts = map[string]bool{
	"recall.wait_level":       true,
	"recall.background_level": true,
	"recall.top_k":            true,
	"recall.max_turn_lag":     true,
}

// settingTemperatures are keys whose value is a sampling temperature from 0
// to MaxTemperature; 0 is the provider's default.
var settingTemperatures = map[string]bool{
	"recall_reader.temperature": true,
}

// MaxTemperature is the highest temperature a key takes, the top of the
// providers' common range.
const MaxTemperature = 2.0

// settingValues limits keys that take one of a few values.
var settingValues = map[string][]string{
	"listener.memory":  {"remember", "session"},
	"fillers":          provider.FillerLevels,
	"recall":           provider.RecallModes,
	"recall.tool":      {provider.RecallOn, provider.RecallOff},
	"recall.neighbors": {provider.RecallOn, provider.RecallOff},
	"memorizer.jobs":   {provider.RecallOn, provider.RecallOff},
}

func applyKeys(doc map[string]any, pairs []string) error {
	if len(pairs) == 0 {
		return fail(ExitUsage, "settings set requires key=value")
	}
	for _, pair := range pairs {
		key, val, ok := strings.Cut(pair, "=")
		if !ok || key == "" {
			return fail(ExitUsage, "expected key=value, got %q", pair)
		}
		if key == "embeddings" || strings.HasPrefix(key, "embeddings.") {
			return fail(ExitUsage, "embeddings are deployment config (models.embed_provider), not a presence setting")
		}
		path, known := settingKeys[key]
		if !known {
			return fail(ExitUsage, "unknown setting %q", key)
		}
		if allowed, limited := settingValues[key]; limited && !slices.Contains(allowed, val) {
			return fail(ExitUsage, "%s must be one of %s", key, strings.Join(allowed, ", "))
		}
		if settingCounts[key] {
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 {
				return fail(ExitUsage, "%s must be a whole number, zero or more", key)
			}
			if key == "recall.top_k" && n > provider.MaxRecallTopK {
				return fail(ExitUsage, "%s must be at most %d", key, provider.MaxRecallTopK)
			}
			setPath(doc, path, n)
			continue
		}
		if settingTemperatures[key] {
			f, err := strconv.ParseFloat(val, 64)
			if err != nil || f < 0 || f > MaxTemperature {
				return fail(ExitUsage, "%s must be a number from 0 to %g", key, MaxTemperature)
			}
			setPath(doc, path, f)
			continue
		}
		if settingInts[key] {
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				return fail(ExitUsage, "%s must be a positive integer", key)
			}
			if key == "fillers.after_ms" && n > provider.MaxFillerAfterMs {
				return fail(ExitUsage, "%s must be at most %d", key, provider.MaxFillerAfterMs)
			}
			setPath(doc, path, n)
			continue
		}
		setPath(doc, path, val)
	}
	return nil
}

func setPath(doc map[string]any, path []string, value any) {
	cur := doc
	for _, p := range path[:len(path)-1] {
		next, _ := cur[p].(map[string]any)
		if next == nil {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	cur[path[len(path)-1]] = value
}

func documentMap(raw json.RawMessage) (map[string]any, error) {
	if len(bytesTrim(raw)) == 0 || string(raw) == "null" {
		return map[string]any{}, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}

func bytesTrim(raw json.RawMessage) []byte {
	return []byte(strings.TrimSpace(string(raw)))
}

func prettyJSON(v any) (string, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// unifiedDiff is a line diff of two pretty-printed documents.
func unifiedDiff(fromName, toName, fromText, toText string) string {
	a := splitLines(fromText)
	b := splitLines(toText)
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "--- %s\n+++ %s\n", fromName, toName)
	i, j := 0, 0
	changed := false
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			fmt.Fprintf(&buf, " %s\n", a[i])
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			fmt.Fprintf(&buf, "-%s\n", a[i])
			changed = true
			i++
		default:
			fmt.Fprintf(&buf, "+%s\n", b[j])
			changed = true
			j++
		}
	}
	for ; i < n; i++ {
		fmt.Fprintf(&buf, "-%s\n", a[i])
		changed = true
	}
	for ; j < m; j++ {
		fmt.Fprintf(&buf, "+%s\n", b[j])
		changed = true
	}
	if !changed {
		return "no difference\n"
	}
	return buf.String()
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
