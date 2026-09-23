package harness

import (
	"context"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// injectSystemInstructionCallback copies the presence markdown from ctx onto
// req.Config.SystemInstruction. Must run before history trim so the body is
// counted in the input budget. Shared runners have an empty Instruction.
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
	body := SystemPromptFrom(ctx)
	if body == "" {
		return
	}
	if req.Config == nil {
		req.Config = &genai.GenerateContentConfig{}
	}
	req.Config.SystemInstruction = genai.NewContentFromText(body, genai.RoleUser)
}
