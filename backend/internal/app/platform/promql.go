package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
)

// promQuery runs an instant PromQL query. A missing URL is not an error;
// ok is false and the platform omits the chart.
func (s *Server) promQuery(ctx context.Context, query string) (json.RawMessage, bool, error) {
	base := strings.TrimRight(s.cfg.Platform.PrometheusURL, "/")
	if base == "" {
		return nil, false, nil
	}
	u, err := url.Parse(base + "/api/v1/query")
	if err != nil {
		return nil, false, err
	}
	q := u.Query()
	q.Set("query", query)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, err
	}
	if strings.Contains(base, "monitoring.googleapis.com") {
		ts, err := google.DefaultTokenSource(ctx, "https://www.googleapis.com/auth/monitoring.read")
		if err != nil {
			return nil, false, fmt.Errorf("prometheus token: %w", err)
		}
		tok, err := ts.Token()
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, false, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("prometheus %d", resp.StatusCode)
	}
	return body, true, nil
}
