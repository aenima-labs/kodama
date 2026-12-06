package handoff

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// GCS keeps the record in a Cloud Storage bucket through the JSON API, with
// ifGenerationMatch preconditions. It uses Application Default Credentials
// (the Cloud Run service account).
type GCS struct {
	Bucket string
	Object string
	// Endpoint is the API origin; tests point it at a fake server.
	Endpoint string
	Client   *http.Client
}

// NewGCS returns a store for Object in bucket.
func NewGCS(ctx context.Context, bucket string) (*GCS, error) {
	ts, err := google.DefaultTokenSource(ctx, "https://www.googleapis.com/auth/devstorage.read_write")
	if err != nil {
		return nil, fmt.Errorf("handoff: credentials: %w", err)
	}
	client := oauth2.NewClient(ctx, ts)
	client.Timeout = 10 * time.Second
	return &GCS{Bucket: bucket, Object: Object, Endpoint: "https://storage.googleapis.com", Client: client}, nil
}

// Get implements Store.
func (g *GCS) Get(ctx context.Context) (Record, int64, error) {
	u := fmt.Sprintf("%s/storage/v1/b/%s/o/%s?alt=media", g.Endpoint, url.PathEscape(g.Bucket), url.PathEscape(g.Object))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Record{}, 0, err
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return Record{}, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Record{}, 0, ErrNotFound
	default:
		return Record{}, 0, fmt.Errorf("handoff: get %s: %s: %s", g.Object, resp.Status, bytes.TrimSpace(body))
	}
	gen, err := strconv.ParseInt(resp.Header.Get("X-Goog-Generation"), 10, 64)
	if err != nil {
		return Record{}, 0, fmt.Errorf("handoff: get %s: no generation header", g.Object)
	}
	var rec Record
	if err := json.Unmarshal(body, &rec); err != nil {
		return Record{}, 0, fmt.Errorf("handoff: decode %s: %w", g.Object, err)
	}
	return rec, gen, nil
}

// Put implements Store.
func (g *GCS) Put(ctx context.Context, rec Record, ifGeneration int64) error {
	body, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	q := url.Values{}
	q.Set("uploadType", "media")
	q.Set("name", g.Object)
	q.Set("ifGenerationMatch", strconv.FormatInt(ifGeneration, 10))
	u := fmt.Sprintf("%s/upload/storage/v1/b/%s/o?%s", g.Endpoint, url.PathEscape(g.Bucket), q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusPreconditionFailed:
		return ErrConflict
	default:
		return fmt.Errorf("handoff: put %s: %s: %s", g.Object, resp.Status, bytes.TrimSpace(msg))
	}
}
