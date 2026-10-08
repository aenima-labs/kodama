package harness

import (
	"context"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
)

// injectSystemInstructionCallback copies the presence markdown onto
// req.Config.SystemInstruction on the first model call of the run.
// Must run before history trim so the body is counted in the input budget.
// Shared runners have an empty Instruction. A later call leaves the
// instruction already on the request.
func injectSystemInstructionCallback() func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	return func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
		injectSystemInstruction(ctx, req)
		return nil, nil
	}
}

func injectSystemInstruction(ctx context.Context, req *adkmodel.LLMRequest) {
	if req == nil {
		return
	}
	m := promptctx.MaterializeFrom(ctx)
	if m == nil || m.Sealed() {
		return
	}
	body := m.Turn().System.Text()
	if body == "" {
		return
	}
	if req.Config != nil && req.Config.SystemInstruction != nil {
		return
	}
	if req.Config == nil {
		req.Config = &genai.GenerateContentConfig{}
	}
	req.Config.SystemInstruction = genai.NewContentFromText(body, genai.RoleUser)
}
