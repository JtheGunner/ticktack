package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// ContextSources are the event sources that set or confirm automatic context,
// the keys [context_max_age_by_source] accepts.
var ContextSources = []string{"git", "shell", "title"}

// parseSourceAges validates the [context_max_age_by_source] table. It returns
// nil when the table is absent or empty.
func parseSourceAges(raw map[string]string) (map[string]time.Duration, error) {
	var out map[string]time.Duration
	// Sorted, so the same file always reports the same error first.
	for _, source := range slices.Sorted(maps.Keys(raw)) {
		key := "context_max_age_by_source." + source
		if !slices.Contains(ContextSources, source) {
			return nil, fmt.Errorf("%s: unknown source, use one of %s", key, strings.Join(ContextSources, ", "))
		}
		age, err := parseDuration(key, raw[source], DefaultContextMaxAge)
		if err != nil {
			return nil, err
		}
		if raw[source] == "" {
			continue
		}
		if out == nil {
			out = map[string]time.Duration{}
		}
		out[source] = age
	}
	return out, nil
}
