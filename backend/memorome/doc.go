// Package memorome holds the memorome engine as a library: the page store
// and its hybrid search (store), recall over it at three levels with legs
// that can be switched off (search), and the chunker (chunk). Nothing under
// it imports the rest of Kodama, so it can be used, and later published, on
// its own; boundary_test.go enforces that.
package memorome
