package kdctl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client calls kodama-platform and kodama-api. It never logs the bearer.
type Client struct {
	Platform string
	API      string
	Token    string
	HTTP     *http.Client
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// Do performs one request. base is the platform or API origin. path starts with /.
func (c *Client) Do(ctx context.Context, method, base, path string, body any) (int, []byte, error) {
	var buf io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		buf = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, buf)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return 0, nil, fail(ExitFailure, "%s", redact(c.Token, err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, nil, fail(ExitFailure, "reading the platform response failed")
	}
	return resp.StatusCode, raw, nil
}

func redact(secret, msg string) string {
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
	}
	return msg
}

// JSON calls Do and decodes a 2xx body into dest. dest may be nil.
func (c *Client) JSON(ctx context.Context, method, base, path string, body, dest any) error {
	status, raw, err := c.Do(ctx, method, base, path, body)
	if err != nil {
		return err
	}
	if err := statusError(status, raw); err != nil {
		return err
	}
	if dest == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return fail(ExitFailure, "platform returned %d with unreadable JSON", status)
	}
	return nil
}

func statusError(status int, raw []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	msg := errorMessage(status, raw)
	switch status {
	case http.StatusUnauthorized:
		return fail(ExitUnauth, "%s", msg)
	case http.StatusNotFound:
		return fail(ExitNotFound, "%s", msg)
	case http.StatusBadRequest:
		return fail(ExitValidation, "%s", msg)
	default:
		return fail(ExitFailure, "%s", msg)
	}
}

func errorMessage(status int, raw []byte) string {
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &body) == nil && body.Error != "" && !strings.Contains(strings.ToLower(body.Error), "bearer") {
		return body.Error
	}
	return fmt.Sprintf("platform returned %d", status)
}
