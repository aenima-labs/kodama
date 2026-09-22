//go:build sqlite_fts5

package pipeline

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

func TestAnalyzeStagingBatch_SkipsWithoutVision(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(t.TempDir() + "/kodama.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	repo := data.NewPresenceRepo(db)
	id, err := repo.Create(ctx, "Ada", "donor-ada")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store := data.NewFilesystemMediaStagingStore(db, root)
	batch, err := store.Create(ctx, id, "", []data.StagingFile{{
		Filename: "picnic.jpg",
		MimeType: "image/jpeg",
		Content:  []byte("jpeg"),
	}})
	if err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{Models: config.ModelsConfig{LLMProvider: "ollama-local"}}
	if err := AnalyzeStagingBatch(ctx, cfg, store, repo, batch.ID); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, id, batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != data.StagingStatusSkipped {
		t.Fatalf("status = %q", got.Status)
	}
	var analysis MediaAnalysis
	if err := json.Unmarshal([]byte(got.Analysis), &analysis); err != nil {
		t.Fatal(err)
	}
	if analysis.Reason != "no_vision_provider" {
		t.Fatalf("reason = %q", analysis.Reason)
	}
	if !analysis.Nudge {
		t.Fatal("expected nudge when vision is skipped")
	}
}
