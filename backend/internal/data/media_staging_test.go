//go:build sqlite_fts5

package data_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestMediaStaging_CommitMovesAndKeepsOriginalName(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	id, err := repo.Create(ctx, "Ada", "donor-ada")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	staging := data.NewFilesystemMediaStagingStore(db, root)
	media := data.NewFilesystemMediaStore(db, root)

	batch, err := staging.Create(ctx, id, "family picnic", []data.StagingFile{{
		Filename: "picnic.jpg",
		MimeType: "image/jpeg",
		Content:  []byte("jpeg-bytes"),
	}})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if batch.Status != data.StagingStatusAnalyzing {
		t.Fatalf("status = %q", batch.Status)
	}
	if len(batch.Items) != 1 {
		t.Fatalf("items = %d", len(batch.Items))
	}

	staged := filepath.Join(root, "donor-ada", filepath.FromSlash(batch.Items[0].RelPath))
	if _, err := os.Stat(staged); err != nil {
		t.Fatalf("staged file missing: %v", err)
	}

	committed, err := staging.Commit(ctx, id, batch.ID, "family picnic")
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(committed) != 1 {
		t.Fatalf("committed = %d", len(committed))
	}
	if committed[0].Filename != "picnic.jpg" {
		t.Fatalf("filename = %q", committed[0].Filename)
	}
	if committed[0].Description != "family picnic" {
		t.Fatalf("description = %q", committed[0].Description)
	}
	if committed[0].StoredName == "" || committed[0].StoredName == "picnic.jpg" {
		t.Fatalf("stored name should be uuid+ext, got %q", committed[0].StoredName)
	}

	dest := filepath.Join(root, "donor-ada", "raw", "media", committed[0].StoredName)
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("committed file missing: %v", err)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged file should be gone")
	}

	listed, err := media.List(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Filename != "picnic.jpg" || listed[0].Description != "family picnic" {
		t.Fatalf("list = %+v", listed)
	}
}

func TestMediaStaging_RejectsNonMediaAndCancelDeletes(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	id, err := repo.Create(ctx, "Ada", "donor-ada")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	staging := data.NewFilesystemMediaStagingStore(db, root)

	_, err = staging.Create(ctx, id, "", []data.StagingFile{{
		Filename: "notes.pdf",
		MimeType: "application/pdf",
		Content:  []byte("%PDF"),
	}})
	if err == nil {
		t.Fatal("expected pdf reject")
	}

	batch, err := staging.Create(ctx, id, "", []data.StagingFile{{
		Filename: "clip.mp4",
		MimeType: "video/mp4",
		Content:  []byte("mp4"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(root, "donor-ada", "staging", batch.ID)
	if err := staging.Delete(ctx, id, batch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staging dir should be gone")
	}
	if _, err := staging.Get(ctx, id, batch.ID); err == nil {
		t.Fatal("expected not found after delete")
	}
}
