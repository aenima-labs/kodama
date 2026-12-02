package data

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

type namedListeners map[string]error

func (n namedListeners) GetListener(_ context.Context, id string) (catalog.Listener, error) {
	err, ok := n[id]
	if !ok {
		return catalog.Listener{}, catalog.ErrNotFound
	}
	return catalog.Listener{ID: id}, err
}

func TestCheckClientListenerID(t *testing.T) {
	named, broken := uuid.NewString(), uuid.NewString()
	down := errors.New("catalog is down")
	catalogued := namedListeners{named: nil, broken: down}

	for _, tc := range []struct {
		id        string
		listeners NamedListeners
		want      error
	}{
		{uuid.NewString(), catalogued, nil},
		{"00000000-0000-0000-0000-00000000d00d", catalogued, nil},
		{"eval-0123456789abcdef0123", catalogued, nil},
		{"dev_listener", nil, nil},
		{strings.Repeat("a", 64), nil, nil},
		{named, catalogued, ErrListenerIDNamed},
		{broken, catalogued, down},
		{"", nil, ErrListenerIDFormat},
		{strings.Repeat("a", 65), nil, ErrListenerIDFormat},
		{"Phone", nil, ErrListenerIDFormat},
		{"a.b", nil, ErrListenerIDFormat},
		{"a b", nil, ErrListenerIDFormat},
		{"a/b", nil, ErrListenerIDFormat},
		{"a%", nil, ErrListenerIDFormat},
		{"é", nil, ErrListenerIDFormat},
		{"anonymous-1a2b3c4d", nil, ErrListenerIDFormat},
	} {
		err := CheckClientListenerID(context.Background(), tc.listeners, tc.id)
		if !errors.Is(err, tc.want) {
			t.Errorf("%q: err = %v, want %v", tc.id, err, tc.want)
		}
		// An accepted id names its own folder, so no two share one.
		if err == nil && ListenerCompiledPrefix(tc.id) != KodamaListenersPrefix+tc.id+"/" {
			t.Errorf("%q: folder %q", tc.id, ListenerCompiledPrefix(tc.id))
		}
	}
}
