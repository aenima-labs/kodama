package harness

import (
	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

// injectWorkingMemoryCallback writes the working-memory document into the
// outgoing request on the first model call of the run. A later call in the
// same run, including a tool loop, leaves the request as written.
func injectWorkingMemoryCallback() func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	return func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
		m := promptctx.MaterializeFrom(ctx)
		if m == nil || m.Sealed() || req == nil {
			return nil, nil
		}
		wm, cuts, err := promptctx.RenderWorkingMemory(m.Turn())
		if err != nil {
			return nil, err
		}
		injectWorkingMemory(req, wm)
		emitComposed(ctx, composeDoc(ctx, req, m.Turn(), wm, cuts, m.HistoryDropped()))
		m.Seal()
		return nil, nil
	}
}

// injectWorkingMemory inserts wm immediately before the last user-text
// Content. If a working-memory content is already in the request, it stays.
func injectWorkingMemory(req *adkmodel.LLMRequest, wm string) {
	if req == nil || wm == "" {
		return
	}
	for _, c := range req.Contents {
		if isWorkingMemoryContent(c) {
			return
		}
	}
	wmContent := genai.NewContentFromText(wm, genai.RoleUser)
	idx := lastUserTextIndex(req.Contents)
	if idx < 0 {
		req.Contents = append(req.Contents, wmContent)
		return
	}
	inserted := make([]*genai.Content, 0, len(req.Contents)+1)
	inserted = append(inserted, req.Contents[:idx]...)
	inserted = append(inserted, wmContent)
	inserted = append(inserted, req.Contents[idx:]...)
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
		if !stringsEqualFoldUser(c.Role) {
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
