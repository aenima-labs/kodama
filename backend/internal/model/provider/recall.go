package provider

import (
	"fmt"
	"slices"
	"strings"
)

// RecallSettings says where memorome recall sits on a listener's reply path
// (docs/12-cognition.md §4). The zero value is the shipped behaviour: the
// reply model may call memorome_search, and nothing is recalled for it.
type RecallSettings struct {
	// Mode is one of RecallModes. Empty means RecallModeTool.
	Mode string `json:"mode,omitempty"`
	// Tool says whether memorome_search, memorome_read and memorome_list
	// are offered to the reply model: RecallOn or RecallOff. Empty follows
	// the mode: offered in mode tool, withheld in the others.
	Tool string `json:"tool,omitempty"`
	// Neighbors says whether memorome_neighbors, the walk along a page's
	// links, is offered to the listener's reply model with the lookup
	// tools: RecallOn or RecallOff. Empty is off.
	Neighbors string `json:"neighbors,omitempty"`
	// WaitLevel is the recall level the reply waits for (modes wait and
	// both). 0 is the fused search.
	WaitLevel int `json:"wait_level,omitempty"`
	// BackgroundLevel is the recall level of the background job (modes
	// background and both).
	BackgroundLevel int `json:"background_level,omitempty"`
	// TopK is how many pages one recall returns. Zero means the recall
	// default (recall.DefaultK).
	TopK int `json:"top_k,omitempty"`
	// MaxTurnLag drops a background result that is more than this many
	// utterances old when a reply reads it (docs/12-cognition.md §4.1). Zero means no bound:
	// the newest finished result is read however old it is.
	MaxTurnLag int `json:"max_turn_lag,omitempty"`
}

// Recall modes (RecallSettings.Mode).
const (
	// RecallModeTool is the shipped behaviour: the reply model may call
	// memorome_search; nothing is recalled ahead of it.
	RecallModeTool = "tool"
	// RecallModeWait runs recall on the conversation up to the listener's
	// latest words, and the reply waits for it.
	RecallModeWait = "wait"
	// RecallModeBackground starts a recall job when Kodama's own reply
	// exists as text. The next reply reads the newest finished result and
	// never waits for a job.
	RecallModeBackground = "background"
	// RecallModeBoth waits for recall at WaitLevel and also reads the
	// newest finished background result.
	RecallModeBoth = "both"
)

// RecallModes lists the accepted RecallSettings.Mode values.
var RecallModes = []string{RecallModeTool, RecallModeWait, RecallModeBackground, RecallModeBoth}

// Recall switch values (RecallSettings.Tool, ProfileSettings.MemorizerJobs).
const (
	RecallOn  = "on"
	RecallOff = "off"
)

// MaxRecallTopK bounds RecallSettings.TopK: the working-memory slot cannot
// carry more pages than this in any case.
const MaxRecallTopK = 12

// EffectiveMode is the mode with the default filled in.
func (r RecallSettings) EffectiveMode() string {
	if r.Mode == "" {
		return RecallModeTool
	}
	return r.Mode
}

// Waits reports whether the reply waits for recall.
func (r RecallSettings) Waits() bool {
	m := r.EffectiveMode()
	return m == RecallModeWait || m == RecallModeBoth
}

// Background reports whether background recall jobs run and are read.
func (r RecallSettings) Background() bool {
	m := r.EffectiveMode()
	return m == RecallModeBackground || m == RecallModeBoth
}

// Active reports whether any recall fills working memory.
func (r RecallSettings) Active() bool { return r.Waits() || r.Background() }

// ToolOn reports whether the memorome lookup tools are offered to the model.
func (r RecallSettings) ToolOn() bool {
	switch r.Tool {
	case RecallOn:
		return true
	case RecallOff:
		return false
	}
	return !r.Active()
}

// NeighborsOn reports whether memorome_neighbors is offered to the model.
// A walk returns paths and links, not page bodies, so it is never offered
// without the lookup tools that read a page.
func (r RecallSettings) NeighborsOn() bool { return r.Neighbors == RecallOn && r.ToolOn() }

// Validate rejects unknown values, combinations that recall nothing, and
// neighbors without the lookup tools.
func (r RecallSettings) Validate() error {
	if r.Mode != "" && !slices.Contains(RecallModes, r.Mode) {
		return fmt.Errorf("recall: mode must be one of %s", strings.Join(RecallModes, ", "))
	}
	if r.Tool != "" && r.Tool != RecallOn && r.Tool != RecallOff {
		return fmt.Errorf("recall: tool must be %q or %q", RecallOn, RecallOff)
	}
	if r.Neighbors != "" && r.Neighbors != RecallOn && r.Neighbors != RecallOff {
		return fmt.Errorf("recall: neighbors must be %q or %q", RecallOn, RecallOff)
	}
	if !r.Active() && r.Tool == RecallOff {
		return fmt.Errorf("recall: mode %s with tool off leaves the reply without any recall", RecallModeTool)
	}
	if r.Neighbors == RecallOn && !r.ToolOn() {
		return fmt.Errorf("recall: neighbors on needs the lookup tools (tool %q)", RecallOn)
	}
	if r.WaitLevel < 0 || r.BackgroundLevel < 0 {
		return fmt.Errorf("recall: levels must not be negative")
	}
	if r.TopK < 0 || r.TopK > MaxRecallTopK {
		return fmt.Errorf("recall: top_k must be between 0 and %d", MaxRecallTopK)
	}
	if r.MaxTurnLag < 0 {
		return fmt.Errorf("recall: max_turn_lag must not be negative")
	}
	return nil
}

// overlayRecall replaces the whole block when the override names any part
// of it. The placement is one decision, and a level or a bound of 0 could
// not be set back field by field, because 0 is also "not named".
func overlayRecall(base, o RecallSettings) RecallSettings {
	if o == (RecallSettings{}) {
		return base
	}
	return o
}

// MemorizerJobsOff reports whether the presence's sessions are kept away
// from the memorizer (ProfileSettings.MemorizerJobs).
func (s ProfileSettings) MemorizerJobsOff() bool { return s.MemorizerJobs == RecallOff }

func validateMemorizerJobs(v string) error {
	if v != "" && v != RecallOn && v != RecallOff {
		return fmt.Errorf("memorizer_jobs must be %q or %q", RecallOn, RecallOff)
	}
	return nil
}
