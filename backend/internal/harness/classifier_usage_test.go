package harness

import (
	"context"
	"iter"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/usage"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type usageClassifier struct{}

func (usageClassifier) Name() string { return "usage-classifier" }

func (usageClassifier) GenerateContent(context.Context, *adkmodel.LLMRequest, bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		yield(&adkmodel.LLMResponse{
			Content: genai.NewContentFromText(`{"x":1}`, genai.RoleModel),
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount: 1200, CandidatesTokenCount: 30, CachedContentTokenCount: 800,
			},
		}, nil)
	}
}

// Guard spend used to be invisible: classifier calls were never recorded on
// the session's usage. Each now lands under its own component.
func TestRunClassifierRecordsUsage(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: usageClassifier{}})
	ctx, flush := usage.Bind(context.Background(), usage.Meta{PresenceID: "p", SessionID: "s"})
	if _, err := vs.runClassifier(ctx, "uncited-claim", "system", "user", nil); err != nil {
		t.Fatal(err)
	}
	var got data.UsageDelta
	flush(func(d data.UsageDelta) { got = d })
	if len(got.Buckets) != 1 {
		t.Fatalf("buckets = %+v", got.Buckets)
	}
	b := got.Buckets[0]
	if b.Component != "classifier.uncited-claim" || b.InputTokens != 1200 || b.OutputTokens != 30 || b.CachedTokens != 800 {
		t.Fatalf("bucket = %+v", b)
	}
}

func (usageClassifier) Capabilities() adkmodel.Capabilities { return adkmodel.Capabilities{} }
