package telemetry

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

const responsesRequestJSON = `{
	"model":"gpt-5.6-luna",
	"temperature":0.2,
	"reasoning":{"effort":"low"},
	"instructions":"You are Kodama",
	"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Where did Elias spend summers?"}]}],
	"tools":[{"type":"function","name":"cite"}],
	"unknown_field":"drop-me"
}`

const responsesResponseJSON = `{
	"id":"resp_abc",
	"status":"completed",
	"model":"gpt-5.6-luna",
	"instructions":"You are Kodama",
	"temperature":0.2,
	"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"At the cottage."}]}],
	"usage":{"input_tokens":10,"output_tokens":4,"total_tokens":14}
}`

func TestHTTPCapture_RecordsChildNotParent(t *testing.T) {
	rec, sink := withSinkRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, true)

	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		gotBody = raw
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(responsesResponseJSON))
	}))
	t.Cleanup(srv.Close)

	parentCtx, parent := Tracer().Start(context.Background(), "generate_content gpt")
	req, err := http.NewRequestWithContext(parentCtx, http.MethodPost, srv.URL+"/v1/responses", strings.NewReader(responsesRequestJSON))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer sk-secret")
	req.Header.Set("Content-Type", "application/json")

	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	gotResp, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read resp: %v", err)
	}
	_ = resp.Body.Close()
	parent.End()

	if string(gotBody) != responsesRequestJSON {
		t.Fatalf("server body = %s", gotBody)
	}
	if string(gotResp) != responsesResponseJSON {
		t.Fatalf("caller body = %s", gotResp)
	}

	var child, parentSpan sdktrace.ReadOnlySpan
	for _, s := range rec.Ended() {
		switch s.Name() {
		case "openai.responses":
			child = s
		case "generate_content gpt":
			parentSpan = s
		}
	}
	if child == nil {
		t.Fatal("missing openai.responses span")
	}
	if parentSpan == nil {
		t.Fatal("missing parent span")
	}
	if child.Parent().SpanID() != parent.SpanContext().SpanID() {
		t.Fatalf("child parent = %s, want %s", child.Parent().SpanID(), parent.SpanContext().SpanID())
	}
	if spanAttr(parentSpan, "gen_ai.request.model") != "" {
		t.Fatalf("parent has model attr: %v", parentSpan.Attributes())
	}
	if spanAttr(child, "kodama.openai.request") != "" {
		t.Fatalf("request blob on span: %v", child.Attributes())
	}
	if spanAttr(child, "gen_ai.request.model") != "gpt-5.6-luna" {
		t.Fatalf("model = %q", spanAttr(child, "gen_ai.request.model"))
	}
	if spanAttrFloat(child, "gen_ai.request.temperature") != 0.2 {
		t.Fatalf("temperature = %v", spanAttrFloat(child, "gen_ai.request.temperature"))
	}
	if spanAttr(child, "kodama.openai.reasoning_effort") != "low" {
		t.Fatalf("reasoning = %q", spanAttr(child, "kodama.openai.reasoning_effort"))
	}
	if spanAttr(child, "kodama.openai.response_id") != "resp_abc" {
		t.Fatalf("response_id = %q", spanAttr(child, "kodama.openai.response_id"))
	}
	if spanAttrInt(child, "kodama.openai.status") != 200 {
		t.Fatalf("status attr = %v", child.Attributes())
	}
	if spanAttrInt(child, "gen_ai.usage.input_tokens") != 10 {
		t.Fatalf("input_tokens = %d", spanAttrInt(child, "gen_ai.usage.input_tokens"))
	}
	for _, kv := range child.Attributes() {
		switch kv.Value.Type() {
		case attribute.BOOL, attribute.INT64, attribute.FLOAT64, attribute.STRING:
		default:
			t.Fatalf("non-scalar attribute %s type %s", kv.Key, kv.Value.Type())
		}
	}

	dumps := sink.Take(child.SpanContext().TraceID().String(), child.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	in := dumps[0].Input
	if in["instructions"] != "You are Kodama" {
		t.Fatalf("input.instructions = %#v", in["instructions"])
	}
	items, ok := in["input"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("input.input = %#v", in["input"])
	}
	if _, ok := in["tools"]; !ok {
		t.Fatal("input.tools missing")
	}
	for _, key := range []string{"model", "temperature", "unknown_field", "headers", "method"} {
		if _, ok := in[key]; ok {
			t.Fatalf("%s in input: %#v", key, in)
		}
	}
	out, ok := dumps[0].Output.([]any)
	if !ok || len(out) != 1 {
		t.Fatalf("output = %#v", dumps[0].Output)
	}
	item, ok := out[0].(map[string]any)
	if !ok || item["type"] != "message" {
		t.Fatalf("item = %#v", out[0])
	}
}

func TestHTTPCapture_NonGenerationPathStartsNoSpan(t *testing.T) {
	rec := withSpanRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/embeddings", strings.NewReader(`{"model":"text-embedding-3-small"}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()
	if len(rec.Ended()) != 0 {
		t.Fatalf("ended = %d", len(rec.Ended()))
	}
}

func TestHTTPCapture_NamespaceOffIsPassthrough(t *testing.T) {
	rec := withSpanRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": false},
	}, true)

	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		gotBody = raw
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	parentCtx, parent := Tracer().Start(context.Background(), "generate_content gpt")
	payload := `{"model":"gpt-4.1"}`
	req, err := http.NewRequestWithContext(parentCtx, http.MethodPost, srv.URL+"/v1/responses", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()
	parent.End()

	if string(gotBody) != payload {
		t.Fatalf("server body = %s", gotBody)
	}
	for _, s := range rec.Ended() {
		if s.Name() == "openai.responses" {
			t.Fatal("openai.responses span started while openai.http is off")
		}
	}
}

func TestHTTPCapture_PeekErrorStillRoundTrips(t *testing.T) {
	rec := withSpanRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, true)

	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		gotBody = raw
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	payload := `{"model":"gpt-4.1"}`
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/responses", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return nil, errors.New("getbody")
	}

	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()
	if string(gotBody) != payload {
		t.Fatalf("server body = %s", gotBody)
	}
	var child sdktrace.ReadOnlySpan
	for _, s := range rec.Ended() {
		if s.Name() == "openai.responses" {
			child = s
		}
	}
	if child == nil {
		t.Fatal("missing openai.responses span")
	}
	if spanAttr(child, "gen_ai.request.model") != "" {
		t.Fatalf("request recorded after peek failure: %v", child.Attributes())
	}
}

func TestHTTPCapture_ChatCompletionsRecordsStatusOnly(t *testing.T) {
	rec, sink := withSinkRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hi"}}]}`))
	}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/chat/completions", strings.NewReader(`{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()

	var child sdktrace.ReadOnlySpan
	for _, s := range rec.Ended() {
		if s.Name() == "openai.responses" {
			child = s
		}
	}
	if child == nil {
		t.Fatal("missing openai.responses span")
	}
	if spanAttrInt(child, "kodama.openai.status") != 200 {
		t.Fatalf("status = %v", child.Attributes())
	}
	if spanAttr(child, "gen_ai.request.model") != "" {
		t.Fatalf("chat completions set model attr: %v", child.Attributes())
	}
	dumps := sink.Take(child.SpanContext().TraceID().String(), child.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if dumps[0].Input != nil || dumps[0].Output != nil {
		t.Fatalf("io = %#v %#v", dumps[0].Input, dumps[0].Output)
	}
}

func TestHTTPCapture_EventStreamDoesNotBufferBody(t *testing.T) {
	rec, sink := withSinkRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, true)

	const sse = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sse))
	}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/responses", strings.NewReader(`{"model":"gpt-5.6-luna","input":"hi"}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read resp: %v", err)
	}
	_ = resp.Body.Close()
	if string(got) != sse {
		t.Fatalf("caller body = %q", got)
	}

	var child sdktrace.ReadOnlySpan
	for _, s := range rec.Ended() {
		if s.Name() == "openai.responses" {
			child = s
		}
	}
	if child == nil {
		t.Fatal("missing openai.responses span")
	}
	if spanAttrInt(child, "kodama.openai.status") != 200 {
		t.Fatalf("status = %v", child.Attributes())
	}
	dumps := sink.Take(child.SpanContext().TraceID().String(), child.SpanContext().SpanID().String())
	if len(dumps) != 1 {
		t.Fatalf("dumps = %d", len(dumps))
	}
	if dumps[0].Output != nil {
		t.Fatalf("stream output captured: %#v", dumps[0].Output)
	}
}

func TestHTTPCapture_ErrorObjectAndStatus(t *testing.T) {
	_, sink := withSinkRecorder(t)
	swapInstruments(t, map[string]any{
		"default": true,
		"openai":  map[string]any{"http": true},
	}, true)

	const errBody = `{"error":{"message":"Unsupported parameter: 'temperature' is not supported with this model.","type":"invalid_request_error","param":"temperature","code":"unsupported_parameter"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(errBody))
	}))
	t.Cleanup(srv.Close)

	parentCtx, parent := Tracer().Start(context.Background(), "kodama.classifier.greeting")
	req, err := http.NewRequestWithContext(parentCtx, http.MethodPost, srv.URL+"/v1/responses", strings.NewReader(`{"model":"gpt-5.6-luna","temperature":0}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()
	parent.End()

	dumps := sink.Take(parent.SpanContext().TraceID().String(), parent.SpanContext().SpanID().String())
	var got *SpanDump
	for i := range dumps {
		if dumps[i].Name == "openai.responses" {
			got = &dumps[i]
		}
	}
	if got == nil {
		t.Fatalf("openai.responses missing, dumps = %d", len(dumps))
	}
	if got.Output != nil {
		t.Fatalf("output = %#v", got.Output)
	}
	errObj, ok := got.Error.(map[string]any)
	if !ok {
		t.Fatalf("error = %#v", got.Error)
	}
	if errObj["message"] != "Unsupported parameter: 'temperature' is not supported with this model." ||
		errObj["type"] != "invalid_request_error" ||
		errObj["param"] != "temperature" ||
		errObj["code"] != "unsupported_parameter" {
		t.Fatalf("error = %#v", errObj)
	}
	if got.Status.Code != "error" || got.Status.Message != errObj["message"] {
		t.Fatalf("status = %+v", got.Status)
	}
}

func spanAttr(span sdktrace.ReadOnlySpan, key string) string {
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key {
			return kv.Value.AsString()
		}
	}
	return ""
}

func spanAttrInt(span sdktrace.ReadOnlySpan, key string) int64 {
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key && kv.Value.Type() == attribute.INT64 {
			return kv.Value.AsInt64()
		}
	}
	return 0
}

func spanAttrFloat(span sdktrace.ReadOnlySpan, key string) float64 {
	for _, kv := range span.Attributes() {
		if string(kv.Key) == key && kv.Value.Type() == attribute.FLOAT64 {
			return kv.Value.AsFloat64()
		}
	}
	return 0
}
