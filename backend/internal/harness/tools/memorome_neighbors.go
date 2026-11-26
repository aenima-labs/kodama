package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	adkagent "google.golang.org/adk/v2/agent"
)

// ---- memorome_neighbors --------------------------------------------------------

// MemoromeNeighborsDescription is the tool description for registration:
//
//	tools.New(tools.Config{Name: "memorome_neighbors", Description: tools.MemoromeNeighborsDescription}, tools.MemoromeNeighbors)
const MemoromeNeighborsDescription = "List the pages one link away from a compiled memorome page, in both directions, without a search query: the people, places, events and associations the donor connected to it. Pass kind to follow one link kind (about, mentions, part_of, recalled_with, reminds_of, led_to, …). Superseded pages are left out unless historical is true."

type MemoromeNeighborsInput struct {
	Path string `json:"path"`
	// Kind keeps links of one kind only.
	Kind string `json:"kind,omitempty"`
	// Historical keeps superseded pages ("what did she used to think").
	Historical bool `json:"historical,omitempty"`
}

type MemoromeNeighbor struct {
	Path              string   `json:"path"`
	Title             string   `json:"title"`
	Direction         string   `json:"direction"` // out: this page links to it; in: it links to this page
	Kind              string   `json:"kind"`
	Importance        string   `json:"importance,omitempty"`
	ImportanceContext string   `json:"importance_context,omitempty"`
	StatedBy          string   `json:"stated_by,omitempty"`
	Cues              []string `json:"cues,omitempty"`
	Superseded        bool     `json:"superseded,omitempty"`
}

type MemoromeNeighborsOutput struct {
	Path      string             `json:"path"`
	Neighbors []MemoromeNeighbor `json:"neighbors"`
}

// neighborStore is the optional part of the page store that walks links.
type neighborStore interface {
	Neighbors(ctx context.Context, presenceID string, paths []string, kind string, filter data.PageFilter) ([]data.Neighbor, error)
}

var importanceNames = map[int]string{1: "low", 2: "medium", 3: "high"}

// MemoromeNeighbors walks one link from a page. It stays inside the subject
// the session may read, as memorome_search does.
func MemoromeNeighbors(ctx adkagent.Context, input MemoromeNeighborsInput) (MemoromeNeighborsOutput, error) {
	sc, ok := FromContext(ctx)
	if !ok {
		return MemoromeNeighborsOutput{}, fmt.Errorf("memorome_neighbors: no session context")
	}
	path, err := data.NormalizeCompiledPath(input.Path)
	if err != nil {
		return MemoromeNeighborsOutput{}, fmt.Errorf("memorome_neighbors: %w", err)
	}
	if err := denyKodamaAccess(sc, path); err != nil {
		return MemoromeNeighborsOutput{}, fmt.Errorf("memorome_neighbors: %w", err)
	}
	store, ok := sc.MemoromePages.(neighborStore)
	if !ok {
		return MemoromeNeighborsOutput{}, fmt.Errorf("memorome_neighbors: this store keeps no links")
	}
	subject := ""
	if data.IsKodamaPath(path) {
		subject = string(memorome.SubjectKodama)
	}
	filter := memorome.SearchFilter(sc.Role, subject, sc.SearchSubject, sc.ListenerID)
	if input.Historical {
		filter.Superseded = data.SupersededIncluded
	}
	found, err := store.Neighbors(ctx, sc.PresenceID, []string{path}, strings.TrimSpace(input.Kind), filter)
	if err != nil {
		return MemoromeNeighborsOutput{}, fmt.Errorf("memorome_neighbors: %w", err)
	}
	out := MemoromeNeighborsOutput{Path: path, Neighbors: make([]MemoromeNeighbor, 0, len(found))}
	for _, n := range found {
		if denyKodamaAccess(sc, n.Path) != nil {
			continue
		}
		out.Neighbors = append(out.Neighbors, MemoromeNeighbor{
			Path:              n.Path,
			Title:             n.Title,
			Direction:         n.Direction,
			Kind:              n.Kind,
			Importance:        importanceNames[n.Importance],
			ImportanceContext: n.ImportanceContext,
			StatedBy:          n.StatedBy,
			Cues:              n.Cues,
			Superseded:        n.Status == data.StatusSuperseded,
		})
	}
	return out, nil
}
