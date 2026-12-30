//go:build sqlite_fts5

package pipeline

import (
	"context"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestEmbedConversation_ReportsADatabaseError(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	repo := data.NewConversationRepo(db)
	if err := embedConversation(ctx, "no-such-turn", repo, nil); err != nil {
		t.Fatalf("a turn that is gone: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := embedConversation(cancelled, "no-such-turn", repo, nil); err == nil {
		t.Fatal("a failed query was taken for a turn already embedded")
	}
}
