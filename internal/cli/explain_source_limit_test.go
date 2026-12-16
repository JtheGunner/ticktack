package cli

import (
	"strings"
	"testing"
)

func TestExplainStaleMessageNamesTheLimitThatApplied(t *testing.T) {
	tests := []struct {
		name         string
		source, from string
		want         string
	}{
		{"general limit", "", "", "limit 6h (context_max_age);"},
		{"limit of a source", "title", "", "limit 6h (context_max_age_by_source.title);"},
		{"counted from an earlier confirmation", "git", "09:00:00", "limit 6h (context_max_age_by_source.git, counted from the confirmation at 09:00:00);"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := msgExplainStale("reason", "09:20:00", "6h", tt.source, tt.from, false)
			if !strings.Contains(got, tt.want) {
				t.Errorf("message %q does not contain %q", got, tt.want)
			}
		})
	}
}
