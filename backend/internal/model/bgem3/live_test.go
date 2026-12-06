//go:build live

// cspell:words Missä työskenteli ennen kuin muutti Helsinkiin kirjoitti kirjeen henkilökunnalle lokakuussa

// Live checks against the real runtimes. Not part of the normal suite:
//
//	BGEM3_LLAMACPP_URL=http://localhost:8081 OPENROUTER_API_KEY=... \
//	    go test -tags live -run Live -v ./internal/model/bgem3/
//
// Each runtime runs only when its variable is set. OpenRouter is paid
// (about $0.000001 a run).
package bgem3

import (
	"context"
	"math"
	"os"
	"testing"
	"time"
)

var liveTexts = []string{
	"Where did Aina work before she moved to Helsinki?",
	"Missä Aina työskenteli ennen kuin hän muutti Helsinkiin?",
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	return dot / math.Sqrt(na*nb)
}

func liveRuntimes(t *testing.T) map[string]*Embedder {
	t.Helper()
	out := map[string]*Embedder{}
	if url := os.Getenv("BGEM3_LLAMACPP_URL"); url != "" {
		e, err := New(Config{Provider: ProviderLlamaCpp, URL: url})
		if err != nil {
			t.Fatal(err)
		}
		out[ProviderLlamaCpp] = e
	}
	if key := os.Getenv("OPENROUTER_API_KEY"); key != "" {
		e, err := New(Config{Provider: ProviderOpenRouter, APIKey: key})
		if err != nil {
			t.Fatal(err)
		}
		out[ProviderOpenRouter] = e
	}
	if len(out) == 0 {
		t.Skip("set BGEM3_LLAMACPP_URL and/or OPENROUTER_API_KEY")
	}
	return out
}

func TestLiveRuntimesAgree(t *testing.T) {
	ctx := context.Background()
	vectors := map[string][][]float32{}
	for name, e := range liveRuntimes(t) {
		for _, text := range liveTexts {
			start := time.Now()
			v, err := e.EmbedQuery(ctx, text)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if len(v) != 1024 {
				t.Fatalf("%s: %d dimensions", name, len(v))
			}
			t.Logf("%s: %d-d in %v", name, len(v), time.Since(start).Round(time.Millisecond))
			vectors[name] = append(vectors[name], v)
		}
		// English and Finnish versions of one question are close.
		if c := cosine(vectors[name][0], vectors[name][1]); c < 0.8 {
			t.Errorf("%s: EN/FI cosine %.3f", name, c)
		}
	}
	a, b := vectors[ProviderLlamaCpp], vectors[ProviderOpenRouter]
	if a == nil || b == nil {
		return
	}
	for i := range liveTexts {
		c := cosine(a[i], b[i])
		t.Logf("laptop vs OpenRouter, text %d: cosine %.5f", i, c)
		if c < 0.995 {
			t.Errorf("text %d: laptop and OpenRouter differ, cosine %.5f", i, c)
		}
	}
}

func TestLiveLongDocumentIsCapped(t *testing.T) {
	long := ""
	for len(long) < 40_000 {
		long += "Aina kirjoitti kirjeen henkilökunnalle lokakuussa 2009. "
	}
	for name, e := range liveRuntimes(t) {
		if _, err := e.EmbedDocument(context.Background(), long); err != nil {
			t.Errorf("%s: a 40,000-character page failed: %v", name, err)
		}
	}
}
