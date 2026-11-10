// cspell:words Aina Kajsa

package kdctl

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSummarizeSessionShowsHeldTurns(t *testing.T) {
	t.Parallel()
	var doc sessionDoc
	raw := `{"session_id":"c7c440a6","turns":[
		{"index":0,"kind":"user","addressed":true,"user":"hello"},
		{"index":1,"kind":"ambient","addressed":false,"user":"So I'd like to ask Aina and Kajsa"}
	]}`
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	got := summarizeSession(doc)
	if !strings.Contains(got, `turn 1  held, not addressed: "So I'd like to ask Aina and Kajsa"`) {
		t.Fatalf("summary:\n%s", got)
	}
	if strings.Contains(got, "turn 0  held") {
		t.Fatalf("addressed turn shown as held:\n%s", got)
	}
}
