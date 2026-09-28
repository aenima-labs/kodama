package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/attribute"
)

const openaiHTTPNamespace = "openai.http"

// HTTPCapture records POST /responses and POST /chat/completions on a child
// span named openai.responses. The parent span is not written. When
// openai.http is off, RoundTrip delegates without reading the body.
// Capture errors are logged; the inner RoundTrip still runs and its result is
// the return value.
func HTTPCapture(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return &httpCapture{next: next}
}

type httpCapture struct {
	next http.RoundTripper
}

func (t *httpCapture) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || !generationPath(req.URL.Path) || !Enabled(openaiHTTPNamespace) {
		return t.next.RoundTrip(req)
	}
	doc, capErr := captureDocument(req)
	if capErr != nil {
		slog.Error("openai http capture", "err", capErr)
	}
	var resp *http.Response
	err := Run(req.Context(), "openai.responses", func(ctx context.Context) error {
		if doc != "" {
			Set(ctx, attribute.String("kodama.openai.request", doc))
		}
		child := req.Clone(ctx)
		var tripErr error
		resp, tripErr = t.next.RoundTrip(child)
		if resp != nil {
			Set(ctx, attribute.Int("kodama.openai.status", resp.StatusCode))
		}
		return tripErr
	}, WithNamespace(openaiHTTPNamespace))
	return resp, err
}

func generationPath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	return strings.HasSuffix(path, "/responses") || strings.HasSuffix(path, "/chat/completions")
}

func captureDocument(req *http.Request) (string, error) {
	body, err := peekRequestBody(req)
	if err != nil {
		return "", err
	}
	return requestDocument(req, body)
}

func peekRequestBody(req *http.Request) ([]byte, error) {
	if req.GetBody != nil {
		rc, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}
	if req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}
	raw, err := io.ReadAll(req.Body)
	closeErr := req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(raw)), nil
	}
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return raw, closeErr
	}
	return raw, nil
}

func requestDocument(req *http.Request, body []byte) (string, error) {
	doc := map[string]any{
		"method":  req.Method,
		"url":     req.URL.String(),
		"headers": redactedHeaders(req.Header),
	}
	if len(body) > 0 {
		var parsed any
		if json.Unmarshal(body, &parsed) == nil {
			doc["body"] = parsed
		} else {
			doc["body"] = string(body)
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func redactedHeaders(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, vs := range h {
		if redactHeaderName(k) {
			out[k] = []string{"redacted"}
			continue
		}
		cp := make([]string, len(vs))
		copy(cp, vs)
		out[k] = cp
	}
	return out
}

func redactHeaderName(k string) bool {
	switch strings.ToLower(k) {
	case "authorization", "api-key":
		return true
	default:
		return false
	}
}
