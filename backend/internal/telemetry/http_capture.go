package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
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
	reqBody, capErr := peekRequestBody(req)
	if capErr != nil {
		slog.Error("openai http capture", "err", capErr)
	}
	isResponses := responsesPath(req.URL.Path)
	var resp *http.Response
	err := Run(req.Context(), "openai.responses", func(ctx context.Context) error {
		var reqObj map[string]any
		if isResponses {
			reqObj = decodeObject("openai http capture request", reqBody)
			if attrs := responsesRequestAttrs(reqObj); len(attrs) > 0 {
				Set(ctx, attrs...)
			}
		}
		child := req.Clone(ctx)
		var tripErr error
		resp, tripErr = t.next.RoundTrip(child)
		if resp != nil {
			Set(ctx, attribute.Int("kodama.openai.status", resp.StatusCode))
		}
		var respObj map[string]any
		if isResponses && resp != nil && !eventStream(resp) {
			raw, peekErr := peekResponseBody(resp)
			if peekErr != nil {
				slog.Error("openai http capture", "err", peekErr)
			} else {
				respObj = decodeObject("openai http capture response", raw)
				if attrs := responsesResponseAttrs(respObj); len(attrs) > 0 {
					Set(ctx, attrs...)
				}
			}
		}
		attachSpanIO(ctx, responsesRequestInput(reqObj), responsesResponseOutput(respObj))
		if errObj := responsesResponseError(respObj); errObj != nil {
			attachSpanError(ctx, errObj)
		}
		if resp != nil && resp.StatusCode >= 400 {
			msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
			if errObj, ok := asObject(respObj["error"]); ok {
				if text, ok := stringVal(errObj["message"]); ok {
					msg = text
				}
			}
			Fail(trace.SpanFromContext(ctx), errors.New(msg))
		}
		return tripErr
	}, WithNamespace(openaiHTTPNamespace))
	return resp, err
}

func generationPath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	return strings.HasSuffix(path, "/responses") || strings.HasSuffix(path, "/chat/completions")
}

func responsesPath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	return strings.HasSuffix(path, "/responses")
}

func eventStream(resp *http.Response) bool {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	return strings.Contains(ct, "text/event-stream")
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

func peekResponseBody(resp *http.Response) ([]byte, error) {
	if resp.Body == nil || resp.Body == http.NoBody {
		return nil, nil
	}
	raw, err := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return raw, closeErr
	}
	return raw, nil
}

func decodeObject(logKey string, raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		slog.Error(logKey, "err", err)
		return nil
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil
	}
	return obj
}
