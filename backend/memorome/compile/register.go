package compile

import (
	adkagent "google.golang.org/adk/v2/agent"
	adktool "google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

// newTool declares one of the memorizer's tools. Every call goes through
// observe when it is set, as Kodama's tools.New puts each call on a span.
func newTool[I, O any](observe Observer, name, description string, fn func(adkagent.Context, I) (O, error)) (adktool.Tool, error) {
	cfg := functiontool.Config{Name: name, Description: description}
	if observe == nil {
		return functiontool.New(cfg, fn)
	}
	return functiontool.New(cfg, func(ctx adkagent.Context, in I) (O, error) {
		var out O
		got, err := observe(ctx, name, in, func() (any, error) {
			o, err := fn(ctx, in)
			out = o
			return o, err
		})
		if err != nil {
			return out, err
		}
		if o, ok := got.(O); ok {
			out = o
		}
		return out, nil
	})
}
