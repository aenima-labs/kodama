package store

import "testing"

func TestFusionRules(t *testing.T) {
	cos := func(c float64) *ChunkMatch { return &ChunkMatch{Cosine: c} }
	best := 10.0
	// A page found by both legs: cosine 0.6, BM25 5 (half the best), ranked
	// 3rd by keywords and 1st by cosine.
	both := searchRow{bm25: 5, chunk: cos(0.6), lexRank: 3, cosRank: 1}
	// A keyword hit with a BM25 under the floor and no vector.
	weak := searchRow{bm25: KeywordFloor / 2, lexRank: 9}

	if got, want := (Fusion{}).score(both, best), 0.6+KeywordWeight*0.5; !near(got, want) {
		t.Errorf("score fusion = %v, want %v", got, want)
	}
	if got := (Fusion{}).score(weak, best); got != 0 {
		t.Errorf("score fusion counts a hit under the floor: %v", got)
	}
	if got, want := (Fusion{NoFloor: true}).score(weak, best), KeywordWeight*(KeywordFloor/2)/best; !near(got, want) {
		t.Errorf("no-floor fusion = %v, want %v", got, want)
	}
	if got, want := (Fusion{RRF: true}).score(both, best), 1.0/(RRFConstant+3)+1.0/(RRFConstant+1); !near(got, want) {
		t.Errorf("rank fusion = %v, want %v", got, want)
	}
	if got, want := (Fusion{RRF: true}).score(weak, best), 1.0/(RRFConstant+9); !near(got, want) {
		t.Errorf("rank fusion of a keyword-only hit = %v, want %v", got, want)
	}
	if fusedScore(both, best) != (Fusion{}).score(both, best) {
		t.Error("fusedScore is not the zero Fusion")
	}
}

func near(a, b float64) bool { d := a - b; return d < 1e-12 && d > -1e-12 }
