package telemetry

import (
	"testing"
)

func TestInstrumentEnabled(t *testing.T) {
	t.Parallel()
	tree := map[string]any{
		"default": true,
		"openai": map[string]any{
			"http": false,
		},
	}
	tests := map[string]struct {
		ns   string
		tree map[string]any
		want bool
	}{
		"http_leaf_false": {
			ns: "openai.http", tree: tree, want: false,
		},
		"openai_map_uses_default": {
			ns: "openai", tree: tree, want: true,
		},
		"unmatched_child_uses_default": {
			ns: "openai.stt", tree: tree, want: true,
		},
		"default_only": {
			ns: "session", tree: tree, want: true,
		},
		"bool_turns_children_off": {
			ns: "openai.http",
			tree: map[string]any{
				"default": true,
				"openai":  false,
			},
			want: false,
		},
		"leaf_true_over_default_false": {
			ns: "openai.http",
			tree: map[string]any{
				"default": false,
				"openai":  map[string]any{"http": true},
			},
			want: true,
		},
		"nil_tree_default_on": {
			ns: "openai.http", tree: nil, want: true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := instrumentEnabled(tc.tree, tc.ns); got != tc.want {
				t.Fatalf("instrumentEnabled(%q) = %v, want %v", tc.ns, got, tc.want)
			}
		})
	}
}

func TestEnabled_TracingOff(t *testing.T) {
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, false)
	if Enabled("openai.http") {
		t.Fatal("Enabled = true while tracing is off")
	}
}
