package harness

import (
	"context"
	"fmt"

	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/prompts"
)

// assembled is the system string and the working-memory YAML for one model call.
// The strings are not written into the ADK session.
type assembled struct {
	system string
	wm     string
}

// assembleTurn fills the role file and renders the briefing. It does not
// read or write an LLMRequest and it does not start a span.
func assembleTurn(turn promptctx.Turn) (assembled, error) {
	var out assembled
	if body := turn.System.Text(); body != "" {
		filled, err := prompts.FillRoleFor(body, prompts.RoleData{
			DonorName:       turn.Brief.DonorName,
			Recall:          turn.Recall.Active,
			NoMemoromeTools: len(turn.WithholdTools) > 0,
			Neighbors:       turn.Recall.Neighbors,
		})
		if err != nil {
			return assembled{}, fmt.Errorf("system instruction: %w", err)
		}
		out.system = filled
	}
	wm, err := promptctx.RenderWorkingMemory(turn)
	if err != nil {
		return assembled{}, err
	}
	out.wm = wm
	return out, nil
}

// materializeRequest replaces SystemInstruction with the filled role file
// and inserts the briefing before this turn's user message. A request that
// already has that briefing is left in place. Tool observations after the
// user message stay after it. History trim runs after both writes so the
// budget includes them.
func materializeRequest(ctx context.Context, label string, req *adkmodel.LLMRequest) (assembled, error) {
	if req == nil {
		return assembled{}, nil
	}
	m := promptctx.MaterializeFrom(ctx)
	if m == nil {
		withholdOptInTools(req, promptctx.Turn{})
		return assembled{}, nil
	}
	turn := m.Turn()
	out, err := assembleTurn(turn)
	if err != nil {
		return assembled{}, err
	}
	if out.system != "" {
		if req.Config == nil {
			req.Config = &genai.GenerateContentConfig{}
		}
		req.Config.SystemInstruction = genai.NewContentFromText(out.system, genai.RoleUser)
	}
	injectWorkingMemory(req, out.wm)
	withholdTools(req, turn.WithholdTools)
	withholdOptInTools(req, turn)
	trimHistoryContents(label, req)
	return out, nil
}

// withholdTools removes the named function declarations from one model
// request. The tools stay registered on the shared agent; a call to a
// withheld name gets ADK's "tool not found" answer.
func withholdTools(req *adkmodel.LLMRequest, names []string) {
	if req == nil || len(names) == 0 {
		return
	}
	drop := make(map[string]struct{}, len(names))
	for _, name := range names {
		drop[name] = struct{}{}
		delete(req.Tools, name)
	}
	if req.Config == nil {
		return
	}
	tools := req.Config.Tools[:0:0]
	for _, tool := range req.Config.Tools {
		if tool == nil || len(tool.FunctionDeclarations) == 0 {
			tools = append(tools, tool)
			continue
		}
		kept := tool.FunctionDeclarations[:0:0]
		for _, decl := range tool.FunctionDeclarations {
			if decl == nil {
				continue
			}
			if _, gone := drop[decl.Name]; !gone {
				kept = append(kept, decl)
			}
		}
		if len(kept) == 0 {
			continue
		}
		copied := *tool
		copied.FunctionDeclarations = kept
		tools = append(tools, &copied)
	}
	req.Config.Tools = tools
}

// withholdOptInTools removes the tools the shared agent carries that a
// presence has to turn on. A request with no turn has none turned on.
func withholdOptInTools(req *adkmodel.LLMRequest, turn promptctx.Turn) {
	if !turn.Recall.Neighbors {
		withholdTools(req, []string{memoromeNeighborsTool})
	}
}

// materializeBeforeModel is the before-model callback. It materializes the
// request. The materialize functions themselves start no spans.
func materializeBeforeModel(label string) func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	return func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
		_, err := materializeRequest(ctx, label, req)
		if err != nil {
			return nil, err
		}
		return nil, nil
	}
}
