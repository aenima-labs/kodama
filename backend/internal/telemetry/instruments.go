package telemetry

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
)

var (
	instrumentsMu sync.RWMutex
	instruments   map[string]any
	tracingOn     bool
)

// Enabled reports whether namespace is on. The most specific bool in the
// otel.instruments tree wins; unmatched names use the nearest ancestor, then
// the root default. Tracing disabled means every namespace is off.
func Enabled(namespace string) bool {
	instrumentsMu.RLock()
	on := tracingOn
	tree := instruments
	instrumentsMu.RUnlock()
	if !on {
		return false
	}
	return instrumentEnabled(tree, namespace)
}

func setInstruments(tree map[string]any, on bool) {
	instrumentsMu.Lock()
	instruments = tree
	tracingOn = on
	instrumentsMu.Unlock()
}

func instrumentEnabled(tree map[string]any, namespace string) bool {
	last := true
	node := tree
	if node == nil {
		return last
	}
	if v, ok := node["default"]; ok {
		last = asBool(v, last)
	}
	if namespace == "" {
		return last
	}
	for _, part := range strings.Split(namespace, ".") {
		if part == "" {
			return last
		}
		v, ok := node[part]
		if !ok {
			return last
		}
		if child, isMap := asMap(v); isMap {
			if d, has := child["default"]; has {
				last = asBool(d, last)
			}
			node = child
			continue
		}
		return asBool(v, last)
	}
	return last
}

func asMap(v any) (map[string]any, bool) {
	switch x := v.(type) {
	case map[string]any:
		return x, true
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[stringifyKey(k)] = val
		}
		return out, true
	default:
		return nil, false
	}
}

func stringifyKey(k any) string {
	if s, ok := k.(string); ok {
		return s
	}
	return fmt.Sprint(k)
}

func asBool(v any, fallback bool) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, err := strconv.ParseBool(x)
		if err != nil {
			return fallback
		}
		return b
	default:
		return fallback
	}
}
