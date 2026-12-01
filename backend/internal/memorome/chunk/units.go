// Package chunk cuts a memorome page body into the pieces Kodama embeds.
//
// Every piece is guaranteed to fit the embedding model's context: the
// laptop's bge-m3 server takes at most 2,048 tokens and rejects longer
// input. The guarantee does not need the model's tokenizer. bge-m3 uses
// XLM-R's SentencePiece unigram model, and every piece it emits is a
// non-empty substring of the normalised text (NFKC, a space as "▁", one
// leading "▁"), so a text has at most as many tokens as its normalised
// text has code points, plus the leading "▁" and the two special tokens.
// Units counts each rune as the code points of its compatibility
// decomposition (NFKD), which is never fewer than NFKC gives, so
//
//	tokens(text) <= Units(text) + 3.
//
// The bound was checked against the pinned llama.cpp server for every
// assigned code point below U+30000 (docs/14-memorome.md §2).
package chunk

import (
	"sync"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Version names the chunking rules and their parameters. Vectors are stored
// with it, and a change re-embeds every page, as a model change does.
const Version = "md1"

const (
	// MaxTokens is the longest input the smallest embedder context takes
	// (the laptop's llama.cpp server, 2,048 tokens).
	MaxTokens = 2048
	// MaxBytes keeps every embedded text inside the embedding client's own
	// input cap (embed_max_chars, 3,000), whether that counts bytes or
	// characters, so the cap never cuts a chunk.
	MaxBytes = 3000

	// Target is the size, in units, the packer fills a chunk to.
	Target = 900
	// Max is the most units of body text in one chunk.
	Max = 1400
	// MaxBodyBytes is the most bytes of body text in one chunk.
	MaxBodyBytes = 2400
	// MaxContext and MaxContextBytes bound the context prefix.
	MaxContext      = 160
	MaxContextBytes = 400

	// specialTokens is the leading "▁" piece and the <s> and </s> tokens.
	specialTokens = 3
)

var unitCache sync.Map // rune -> int

// RuneUnits is the number of code points in r's compatibility
// decomposition, at least 1.
func RuneUnits(r rune) int {
	if r < utf8.RuneSelf {
		return 1
	}
	if v, ok := unitCache.Load(r); ok {
		return v.(int)
	}
	n := utf8.RuneCountInString(norm.NFKD.String(string(r)))
	if n < 1 {
		n = 1
	}
	unitCache.Store(r, n)
	return n
}

// Units is an upper bound on the tokens of s, without the three tokens every
// input adds. Invalid UTF-8 counts one unit a byte, as it is sent as U+FFFD.
func Units(s string) int {
	n := 0
	for _, r := range s {
		n += RuneUnits(r)
	}
	return n
}

// Fits reports whether s can be embedded on every runtime: its token bound
// is within MaxTokens and its length within MaxBytes.
func Fits(s string) bool {
	return len(s) <= MaxBytes && Units(s)+specialTokens <= MaxTokens
}

// Query bounds for FitTail and FitHead: the same as a chunk's, so a query is
// never longer than the texts it is compared with by more than the context.
const (
	maxFitUnits = Max + MaxContext
	maxFitBytes = MaxBodyBytes + MaxContextBytes
)

// FitTail returns the longest end of s that is within a chunk's bounds. A
// search query keeps its newest words.
func FitTail(s string) string {
	units, start := 0, len(s)
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:start])
		u := RuneUnits(r)
		if units+u > maxFitUnits || len(s)-(start-size) > maxFitBytes {
			break
		}
		units += u
		start -= size
	}
	return s[start:]
}

// FitHead returns the longest start of s that is within a chunk's bounds.
func FitHead(s string) string {
	units, end := 0, 0
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		u := RuneUnits(r)
		if units+u > maxFitUnits || end+size > maxFitBytes {
			break
		}
		units += u
		end += size
	}
	return s[:end]
}

// headWithin returns the longest start of s within units and bytes.
func headWithin(s string, maxUnits, maxBytes int) string {
	units, end := 0, 0
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		u := RuneUnits(r)
		if units+u > maxUnits || end+size > maxBytes {
			break
		}
		units += u
		end += size
	}
	return s[:end]
}
