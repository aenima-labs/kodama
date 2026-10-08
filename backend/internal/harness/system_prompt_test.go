package harness

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/prompts"
)

func TestInjectSystemInstruction_SetsConfig(t *testing.T) {
	t.Parallel()
	m := promptctx.NewMaterialize(promptctx.Turn{System: promptctx.NewSystemSource("presence body")})
	ctx := promptctx.WithMaterialize(context.Background(), m)
	req := &adkmodel.LLMRequest{}
	injectSystemInstruction(ctx, req)
	if req.Config == nil || req.Config.SystemInstruction == nil {
		t.Fatal("expected SystemInstruction")
	}
	got := ""
	for _, p := range req.Config.SystemInstruction.Parts {
		if p != nil {
			got += p.Text
		}
	}
	if got != "presence body" {
		t.Fatalf("got %q", got)
	}
}

func TestInjectSystemInstruction_EmptySkips(t *testing.T) {
	t.Parallel()
	req := &adkmodel.LLMRequest{
		Config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText("keep", genai.RoleUser),
		},
	}
	injectSystemInstruction(context.Background(), req)
	got := req.Config.SystemInstruction.Parts[0].Text
	if got != "keep" {
		t.Fatalf("empty ctx overwrote instruction: %q", got)
	}
}

func TestLoadSystemPrompt_MissingFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	vs := NewVoiceSession("sess", "pres", "l1", "listener", VoiceSessionDeps{PresenceSlug: "no-files"})
	err := vs.loadSystemPrompt()
	if err == nil {
		t.Fatal("expected missing file")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want fs.ErrNotExist, got %v", err)
	}
}

func TestLoadSystemPrompt_RequiresCatalogVersion(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	slug := "donor-load"
	if err := prompts.Write(root, slug, prompts.Friend, "hello friend", "", prompts.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	pinned := NewVoiceSession("sess", "pres", "l1", "listener", VoiceSessionDeps{
		PresenceSlug:  slug,
		PromptVersion: "3",
	})
	if err := pinned.loadSystemPrompt(); err != nil {
		t.Fatal(err)
	}
	if pinned.systemSource.Text() != "hello friend" {
		t.Fatalf("body %q", pinned.systemSource.Text())
	}
	if pinned.loadedPromptRef.Name != prompts.Friend || pinned.loadedPromptRef.Version != "3" {
		t.Fatalf("ref %+v", pinned.loadedPromptRef)
	}

	missing := NewVoiceSession("sess", "pres", "l1", "listener", VoiceSessionDeps{PresenceSlug: slug})
	if err := missing.loadSystemPrompt(); err == nil {
		t.Fatal("expected missing catalog version")
	}
}

func TestLoadSystemPrompt_EmptySlug(t *testing.T) {
	t.Parallel()
	vs := NewVoiceSession("sess", "pres", "l1", "listener", VoiceSessionDeps{})
	if err := vs.loadSystemPrompt(); err == nil {
		t.Fatal("expected empty slug error")
	}
}

func TestVoiceSessionRun_MissingPromptFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	vs := NewVoiceSession("sess-run", "pres", "l1", "listener", VoiceSessionDeps{
		PresenceSlug: "missing-run",
	})
	err := vs.Run(context.Background())
	if err == nil {
		t.Fatal("expected Run to fail without prompt file")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want fs.ErrNotExist, got %v", err)
	}
}
