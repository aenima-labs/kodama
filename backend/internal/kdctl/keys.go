package kdctl

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	// listener.memory=session makes every listener session a first meeting
	// (a shared demo sign-in); remember is the default.
	"listener.memory": {"models", "listener_memory"},
	// Recall (docs/12-cognition.md §4). backthought=on reads the snapshot a
	// background job wrote after the previous turns; blocking=on searches on
	// the reply path with the incoming utterance; tool=off withholds the
	// memorome lookup tools. All three are independent.
	"recall.backthought":  {"models", "recall", "backthought"},
	"recall.blocking":     {"models", "recall", "blocking"},
	"recall.tool":         {"models", "recall", "tool"},
	"recall.max_turn_lag": {"models", "recall", "max_turn_lag"},
	"recall.top_k":        {"models", "recall", "top_k"},
	// speech.clauses=on speaks a voice reply's first sentence once it has
	// passed the output checks, before the rest is written.
	"speech.clauses": {"models", "speech", "clauses"},
}

// settingValues limits keys that take one of a few values.
var settingValues = map[string][]string{
	"listener.memory":    {"remember", "session"},
	"recall.backthought": {"on", "off"},
	"recall.blocking":    {"on", "off"},
	"recall.tool":        {"on", "off"},
	"speech.clauses":     {"on", "off"},
}

// settingInts are keys stored as JSON numbers, not strings.
var settingInts = map[string]bool{
	"recall.max_turn_lag": true,
	"recall.top_k":        true,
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
		if settingInts[key] {
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 {
				return fail(ExitUsage, "%s must be a whole number, zero or more", key)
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
