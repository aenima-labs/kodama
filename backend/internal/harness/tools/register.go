package tools

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"github.com/aenimalabs/kodama/internal/telemetry"
)

const toolNamespace = "tools"

// Config is the function-tool declaration passed to New.
type Config = functiontool.Config

// New registers a function tool and records each call on a kodama.tool span.
// The handler still receives the agent context it was given.
func New[I, O any](cfg Config, fn func(adkagent.Context, I) (O, error)) (adktool.Tool, error) {
	return functiontool.New(cfg, func(ctx adkagent.Context, in I) (O, error) {
		var out O
		var fnErr error
		runErr := telemetry.Run(ctx, "kodama.tool."+cfg.Name, func(spanCtx context.Context) error {
			out, fnErr = fn(ctx, in)
			if telemetry.Enabled(toolNamespace) {
				recorded := any(out)
				if fnErr != nil {
					recorded = map[string]any{"error": fnErr.Error()}
				}
				telemetry.AttachIO(spanCtx, in, recorded)
			}
			return fnErr
		}, telemetry.WithNamespace(toolNamespace), telemetry.WithAttributes(
			attribute.String("kodama.operation", "tool"),
			attribute.String("gen_ai.tool.name", cfg.Name),
		))
		if fnErr != nil {
			return out, fnErr
		}
		return out, runErr
	})
}
