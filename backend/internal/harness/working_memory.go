package harness

import (
	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

// injectWorkingMemoryCallback returns a BeforeModelCallback that copies
// the assembled working-memory document from ctx onto the outgoing LLM
// request, as a distinct user Content immediately before the current user
// turn. It does not write into the adk session — history stays the user's
// words — so previous assemblies cannot accumulate or go stale.
//
// Must run *after* history trim so the injected block cannot be dropped as
// "oldest history". Idempotent: any Content that is already a working-memory
// document is stripped before the fresh one is inserted (covers tool-loop
// LLM calls in the same turn, if a prior callback mutation leaked).
func injectWorkingMemoryCallback() func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	return func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
		if req == nil {
			return nil, nil
		}
		wm := promptctx.WorkingMemoryFrom(ctx)
		injectWorkingMemory(req, wm)
		return nil, nil
	}
}

// injectWorkingMemory mutates req.Contents: drop any existing working-memory
// Contents, then insert wm immediately before the last user-text Content.
// Empty wm is still a strip pass (clears a leaked block).
func injectWorkingMemory(req *adkmodel.LLMRequest, wm string) {
	if req == nil {
		return
	}
	out := make([]*genai.Content, 0, len(req.Contents)+1)
	for _, c := range req.Contents {
		if isWorkingMemoryContent(c) {
			continue
		}
		out = append(out, c)
	}
	if wm == "" {
		req.Contents = out
		return
	}
	wmContent := genai.NewContentFromText(wm, genai.RoleUser)
	idx := lastUserTextIndex(out)
	if idx < 0 {
		req.Contents = append(out, wmContent)
		return
	}
	inserted := make([]*genai.Content, 0, len(out)+1)
	inserted = append(inserted, out[:idx]...)
	inserted = append(inserted, wmContent)
	inserted = append(inserted, out[idx:]...)
	req.Contents = inserted
}

func isWorkingMemoryContent(c *genai.Content) bool {
	if c == nil {
		return false
	}
	for _, p := range c.Parts {
		if p == nil || p.Text == "" {
			continue
		}
		return promptctx.IsWorkingMemory(p.Text)
	}
	return false
}

func lastUserTextIndex(contents []*genai.Content) int {
	for i := len(contents) - 1; i >= 0; i-- {
		c := contents[i]
		if c == nil {
			continue
		}
		role := stringsEqualFoldUser(c.Role)
		if !role {
			continue
		}
		for _, p := range c.Parts {
			if p != nil && p.Text != "" {
				return i
			}
		}
	}
	return -1
}

func stringsEqualFoldUser(role string) bool {
	return role == "user" || role == "User"
}
