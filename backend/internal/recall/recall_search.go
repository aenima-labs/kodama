package recall

import "github.com/aenimalabs/kodama/memorome/search"

// The conversation shapes and the level-0 query rules are the memorome
// search package's; these names keep the recall.* spellings.
type Utterance = search.Utterance

const (
	RoleListener = search.RoleListener
	RoleAgent    = search.RoleAgent
	Window       = search.Window
)

var (
	SkipCount = search.SkipCount
	Skipped   = search.Skipped
	Ambience  = search.Ambience
)
