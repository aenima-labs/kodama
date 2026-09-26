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
