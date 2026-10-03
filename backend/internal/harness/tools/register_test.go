package tools_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool/toolconfirmation"

	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

type sessionKey struct{}

type toolCtx struct {
	adkagent.StrictContextMock
}

func (c *toolCtx) ToolConfirmation() *toolconfirmation.ToolConfirmation { return nil }

func withTracing(t *testing.T, instruments map[string]any) {
	t.Helper()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	prev := otel.GetTracerProvider()
	shutdown, err := telemetry.Install(context.Background(), telemetry.Config{
		Enabled:               true,
		CaptureMessageContent: "none",
		Exporter:              "none",
		Instruments:           instruments,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	t.Cleanup(func() {
		if err := shutdown(context.Background()); err != nil {
			t.Errorf("shutdown: %v", err)
		}
		otel.SetTracerProvider(prev)
	})
}

func runTool(t *testing.T, tl any, ctx adkagent.Context, args map[string]any) (map[string]any, error) {
	t.Helper()
	runner, ok := tl.(interface {
		Run(ctx adkagent.Context, args any) (map[string]any, error)
	})
	if !ok {
		t.Fatalf("%T has no Run", tl)
	}
	return runner.Run(ctx, args)
}

type searchIn struct {
	Query string `json:"query"`
}

type searchOut struct {
	Path string `json:"path"`
}

func TestNew_RecordsToolInputAndOutput(t *testing.T) {
	withTracing(t, map[string]any{"default": true})

	base := context.WithValue(context.Background(), sessionKey{}, "keep")
	ctx, parent := telemetry.Tracer().Start(base, "execute_tool memorome_search")

	saw := ""
	tl, err := tools.New(tools.Config{
		Name:        "memorome_search",
		Description: "search",
	}, func(c adkagent.Context, input searchIn) (searchOut, error) {
		v, _ := c.Value(sessionKey{}).(string)
		saw = v
		if input.Query != "Elias" {
			t.Errorf("query = %q", input.Query)
		}
		return searchOut{Path: "compiled/events/railway.md"}, nil
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ac := &toolCtx{StrictContextMock: adkagent.NewStrictContextMock(ctx)}
	result, err := runTool(t, tl, ac, map[string]any{"query": "Elias"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result["path"] != "compiled/events/railway.md" {
		t.Fatalf("result = %v", result)
	}
	if saw != "keep" {
		t.Fatalf("handler context = %q", saw)
	}

	parent.End()
	dump := findSpan(t, parent.SpanContext().TraceID().String(), parent.SpanContext().SpanID().String(), "kodama.tool.memorome_search")
	if dump.ParentSpanID != parent.SpanContext().SpanID().String() {
		t.Fatalf("parent = %s", dump.ParentSpanID)
	}
	if dump.Input["query"] != "Elias" {
		t.Fatalf("input = %v", dump.Input)
	}
	out, ok := dump.Output.(map[string]any)
	if !ok || out["path"] != "compiled/events/railway.md" {
		t.Fatalf("output = %#v", dump.Output)
	}
	if dump.Attributes["kodama.operation"] != "tool" || dump.Attributes["gen_ai.tool.name"] != "memorome_search" {
		t.Fatalf("attrs = %v", dump.Attributes)
	}
}

func TestNew_RecordsHandlerError(t *testing.T) {
	withTracing(t, map[string]any{"default": true})

	ctx, parent := telemetry.Tracer().Start(context.Background(), "execute_tool memorome_search")
	tl, err := tools.New(tools.Config{
		Name:        "memorome_search",
		Description: "search",
	}, func(adkagent.Context, searchIn) (searchOut, error) {
		return searchOut{}, errors.New("missing page")
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ac := &toolCtx{StrictContextMock: adkagent.NewStrictContextMock(ctx)}
	result, err := runTool(t, tl, ac, map[string]any{"query": "Elias"})
	if err == nil || err.Error() != "missing page" {
		t.Fatalf("err = %v", err)
	}
	if result != nil {
		t.Fatalf("result = %v", result)
	}

	parent.End()
	dump := findSpan(t, parent.SpanContext().TraceID().String(), parent.SpanContext().SpanID().String(), "kodama.tool.memorome_search")
	if dump.Input["query"] != "Elias" {
		t.Fatalf("input = %v", dump.Input)
	}
	out, ok := dump.Output.(map[string]any)
	if !ok || out["error"] != "missing page" {
		t.Fatalf("output = %#v", dump.Output)
	}
}

func TestNew_NamespaceOffSkipsSpan(t *testing.T) {
	withTracing(t, map[string]any{
		"default": true,
		"tools":   false,
	})

	ctx, parent := telemetry.Tracer().Start(context.Background(), "execute_tool memorome_search")
	called := false
	tl, err := tools.New(tools.Config{
		Name:        "memorome_search",
		Description: "search",
	}, func(adkagent.Context, searchIn) (searchOut, error) {
		called = true
		return searchOut{Path: "compiled/events/railway.md"}, nil
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ac := &toolCtx{StrictContextMock: adkagent.NewStrictContextMock(ctx)}
	if _, err := runTool(t, tl, ac, map[string]any{"query": "Elias"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !called {
		t.Fatal("handler was not called")
	}

	parent.End()
	dumps := telemetry.Take(parent.SpanContext().TraceID().String(), parent.SpanContext().SpanID().String())
	for _, dump := range dumps {
		if dump.Name == "kodama.tool.memorome_search" {
			t.Fatalf("tool span recorded: %+v", dump)
		}
		if dump.Input != nil || dump.Output != nil {
			t.Fatalf("parent span stored tool io: %+v", dump)
		}
	}
}

func findSpan(t *testing.T, traceID, parentID, name string) telemetry.SpanDump {
	t.Helper()
	dumps := telemetry.Take(traceID, parentID)
	for _, dump := range dumps {
		if dump.Name == name {
			return dump
		}
	}
	names := make([]string, 0, len(dumps))
	for _, dump := range dumps {
		names = append(names, dump.Name)
	}
	t.Fatalf("span %s missing, got %s", name, strings.Join(names, ", "))
	return telemetry.SpanDump{}
}

func TestFunctionToolNewOnlyInRegister(t *testing.T) {
	t.Parallel()
	backend := filepath.Clean(filepath.Join("..", "..", ".."))
	needle := "functiontool." + "New"
	var hits []string
	err := filepath.WalkDir(backend, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// adk-upstream is a copied ADK tree, not Kodama tool registration.
			if d.Name() == "vendor" || d.Name() == "adk-upstream" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || filepath.Base(path) == "register.go" {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(body), needle) {
			hits = append(hits, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) > 0 {
		t.Fatalf("%s outside register.go: %s", needle, strings.Join(hits, ", "))
	}
}
