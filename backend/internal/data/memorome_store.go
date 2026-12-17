package data

// The memorome index lives in memorome/store. These names keep the
// existing data.* spellings working while callers move to the store.

import "github.com/aenimalabs/kodama/memorome/store"

type (
	ChunkEmbedding         = store.ChunkEmbedding
	ChunkMatch             = store.ChunkMatch
	ChunkVector            = store.ChunkVector
	CueHit                 = store.CueHit
	EmbeddingGroup         = store.EmbeddingGroup
	EmbeddingMismatchError = store.EmbeddingMismatchError
	EmbeddingStats         = store.EmbeddingStats
	Link                   = store.Link
	MemoromeHit            = store.MemoromeHit
	MemoromeLogEntry       = store.MemoromeLogEntry
	MemoromeLogRepo        = store.MemoromeLogRepo
	MemoromeLogStore       = store.MemoromeLogStore
	MemoromePage           = store.MemoromePage
	MemoromePageRepo       = store.MemoromePageRepo
	MemoromePageStore      = store.MemoromePageStore
	Neighbor               = store.Neighbor
	PageFacets             = store.PageFacets
	PageFilter             = store.PageFilter
	PageHead               = store.PageHead
	PageImport             = store.PageImport
	PageText               = store.PageText
	Period                 = store.Period
	Revision               = store.Revision
	StoredChunk            = store.StoredChunk
	SupersededPolicy       = store.SupersededPolicy
	Void                   = store.Void
)

var (
	ErrEmbeddingMismatch = store.ErrEmbeddingMismatch
	ErrPageNotFound      = store.ErrPageNotFound
)

const (
	CompiledPrefix        = store.CompiledPrefix
	ExcerptWindow         = store.ExcerptWindow
	KeywordFloor          = store.KeywordFloor
	KeywordWeight         = store.KeywordWeight
	KodamaCompiledPrefix  = store.KodamaCompiledPrefix
	KodamaListenersPrefix = store.KodamaListenersPrefix
	LinkIn                = store.LinkIn
	LinkOut               = store.LinkOut
	StatusSuperseded      = store.StatusSuperseded
	SupersededExcluded    = store.SupersededExcluded
	SupersededInPeriod    = store.SupersededInPeriod
	SupersededIncluded    = store.SupersededIncluded
)

var (
	DonorCompiledFilter    = store.DonorCompiledFilter
	ExcerptSpan            = store.ExcerptSpan
	FacetFilterSQL         = store.FacetFilterSQL
	FacetsOf               = store.FacetsOf
	ImportanceRank         = store.ImportanceRank
	InListenerMemory       = store.InListenerMemory
	IsKodamaPath           = store.IsKodamaPath
	IsVoidPath             = store.IsVoidPath
	KodamaCompiledFilter   = store.KodamaCompiledFilter
	ListenerCompiledFilter = store.ListenerCompiledFilter
	ListenerCompiledPrefix = store.ListenerCompiledPrefix
	ListenerOfPath         = store.ListenerOfPath
	NormalizeCompiledPath  = store.NormalizeCompiledPath
	OffsetsFromHighlight   = store.OffsetsFromHighlight
	ParseLinks             = store.ParseLinks
	ParsePageMetadata      = store.ParsePageMetadata
	ParseRevisions         = store.ParseRevisions
	ParseVoid              = store.ParseVoid
	PathFilterSQL          = store.PathFilterSQL
	ResolvePageFilter      = store.ResolvePageFilter
	YearPeriod             = store.YearPeriod
)

// NewMemoromePageRepo returns the memorome page store on d's database.
func NewMemoromePageRepo(d *DB) *MemoromePageRepo {
	if d == nil {
		return store.NewMemoromePageRepo(nil)
	}
	return store.NewMemoromePageRepo(d.mem)
}

// NewMemoromeLogRepo returns the memorome changelog on d's database.
func NewMemoromeLogRepo(d *DB) *MemoromeLogRepo {
	if d == nil {
		return store.NewMemoromeLogRepo(nil)
	}
	return store.NewMemoromeLogRepo(d.mem)
}

// Memorome returns the memorome store that shares d's database.
func (d *DB) Memorome() *store.DB { return d.mem }
