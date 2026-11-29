package settingsutil

import (
	"context"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestDocumentFromLegacyRemapsRetiredOpenAIModel(t *testing.T) {
	t.Parallel()
	raw := `{"realtime":{"provider":"openai","model":"gpt-4o-mini"}}`
	got, err := DocumentFromLegacy(context.Background(), &config.Config{}, nil, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Unmarshal([]byte(got))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Models.Realtime.Provider != "openai" {
		t.Fatalf("provider = %q, want openai", doc.Models.Realtime.Provider)
	}
	if doc.Models.Realtime.Model == "gpt-4o-mini" {
		t.Fatal("retired model must not be stored after backfill")
	}
	if !strings.HasPrefix(doc.Models.Realtime.Model, "gpt-5.6-") {
		t.Fatalf("model = %q, want a current OpenAI catalog id", doc.Models.Realtime.Model)
	}
}

// A document written before the recall_reader prompt existed gets it pinned
// when it is next completed, and the reader slot filled.
func TestCompletePinsTheRecallReaderOnAnOldDocument(t *testing.T) {
	t.Parallel()
	old, err := Unmarshal([]byte(`{"models":{},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Complete(context.Background(), &config.Config{}, nil, old)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Prompts.RecallReader != 1 {
		t.Fatalf("recall_reader pin = %d, want factory v1", doc.Prompts.RecallReader)
	}
	if doc.Models.RecallReader.Provider == "" || doc.Models.RecallReader.Model == "" {
		t.Fatalf("reader slot not filled: %+v", doc.Models.RecallReader)
	}
	if FactoryBodies()["recall_reader"] == "" {
		t.Fatal("no factory recall_reader body to deploy")
	}
}
