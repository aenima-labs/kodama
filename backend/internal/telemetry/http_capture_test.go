package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestHTTPCapture_RecordsChildNotParent(t *testing.T) {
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

	parentCtx, parent := Tracer().Start(context.Background(), "generate_content gpt")
	payload := `{"model":"gpt-4.1","temperature":0.2,"input":[{"role":"user","content":"hi"}]}`
	req, err := http.NewRequestWithContext(parentCtx, http.MethodPost, srv.URL+"/v1/responses", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer sk-secret")
	req.Header.Set("Content-Type", "application/json")

	resp, err := HTTPCapture(http.DefaultTransport).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()
	parent.End()

	if string(gotBody) != payload {
		t.Fatalf("server body = %s", gotBody)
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
	if spanAttr(parentSpan, "kodama.openai.request") != "" {
		t.Fatalf("parent has request attr: %v", parentSpan.Attributes())
	}

	raw := spanAttr(child, "kodama.openai.request")
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("request json: %v", err)
	}
	headers, _ := doc["headers"].(map[string]any)
	auth, _ := headers["Authorization"].([]any)
	if len(auth) != 1 || auth[0] != "redacted" {
		t.Fatalf("Authorization = %v", headers["Authorization"])
	}
	body, _ := doc["body"].(map[string]any)
	if body["model"] != "gpt-4.1" || body["temperature"] != 0.2 {
		t.Fatalf("body = %#v", body)
	}
	input, _ := body["input"].([]any)
	if len(input) != 1 {
		t.Fatalf("input = %#v", input)
	}
	if spanAttrInt(child, "kodama.openai.status") != 200 {
		t.Fatalf("status attr = %v", child.Attributes())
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
	if spanAttr(child, "kodama.openai.request") != "" {
		t.Fatalf("request recorded after peek failure: %v", child.Attributes())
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
