package store

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParsePageMetadata decodes the memorome_pages.metadata JSON object.
// An empty string is an empty object.
func ParsePageMetadata(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("page metadata: %w", err)
	}
	if m == nil {
		return map[string]any{}, nil
	}
	return m, nil
}

// canonicalMetadata returns the compact JSON form of a metadata object and
// the title stored in it. Title must be a string when present.
func canonicalMetadata(raw string) (string, string, error) {
	m, err := ParsePageMetadata(raw)
	if err != nil {
		return "", "", err
	}
	title, err := metadataTitle(m)
	if err != nil {
		return "", "", err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", "", fmt.Errorf("page metadata: %w", err)
	}
	return string(b), title, nil
}

func metadataTitle(m map[string]any) (string, error) {
	v, ok := m["title"]
	if !ok || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("page metadata: title must be a string")
	}
	return s, nil
}
