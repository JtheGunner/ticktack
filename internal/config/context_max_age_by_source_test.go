package config

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestParseContextMaxAgeBySource(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		want    map[string]time.Duration
		wantErr string
	}{
		{name: "no table means no per-source limit", file: ""},
		{name: "empty table", file: "[context_max_age_by_source]\n"},
		{
			name: "limits per source, zero turns one off",
			file: "[context_max_age_by_source]\ntitle = \"6h\"\nshell = \"30m\"\ngit = \"0\"\n",
			want: map[string]time.Duration{"title": 6 * time.Hour, "shell": 30 * time.Minute, "git": 0},
		},
		{
			name:    "unknown source",
			file:    "[context_max_age_by_source]\nbrowser = \"6h\"\n",
			wantErr: "context_max_age_by_source.browser",
		},
		{
			name:    "a manual pin has its own rule",
			file:    "[context_max_age_by_source]\nmanual = \"6h\"\n",
			wantErr: "context_max_age_by_source.manual",
		},
		{
			name:    "not a duration",
			file:    "[context_max_age_by_source]\ntitle = \"long\"\n",
			wantErr: "context_max_age_by_source.title",
		},
		{
			name:    "negative",
			file:    "[context_max_age_by_source]\ntitle = \"-1h\"\n",
			wantErr: "context_max_age_by_source.title",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tt.file))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to name %s", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(cfg.ContextMaxAgeBySource, tt.want) {
				t.Errorf("limits = %v, want %v", cfg.ContextMaxAgeBySource, tt.want)
			}
		})
	}
}
