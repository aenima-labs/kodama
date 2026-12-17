// Package memorome is the memorome engine as a library. This package holds
// the compiled pages' rules and upkeep: the write guards (links, revisions,
// subjects), contradictions, the indexer that keeps the store in sync with
// the markdown on disk, embedding and re-embedding, and snapshots. The
// packages below it are the page store and hybrid search (store), recall over it
// at three levels with legs that can be switched off (search), and the
// chunker (chunk).
//
// Nothing under memorome/ imports the rest of Kodama, so it can be used,
// and later published, on its own; boundary_test.go enforces that.
package memorome
