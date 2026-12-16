package explain

import (
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/resolver"
	"github.com/JtheGunner/ticktack/internal/sessionizer"
)

// A limit of one source is named with that source, and with the confirmation
// it counts from when a later one with a shorter limit exists.
func TestBlockNamesTheSourceLimitOfStaleContext(t *testing.T) {
	cfg := sessionizer.DefaultConfig()
	cfg.ContextMaxAgeBySource = map[string]time.Duration{"git": 3 * time.Hour, "shell": time.Hour}
	from := func(source string, at time.Time) event.Event {
		return event.Event{At: at, Kind: event.KindContext, Source: source, Repo: "/x", Branch: "ABC-2-fix"}
	}
	events := append([]event.Event{from("git", t0), from("shell", t0.Add(20*time.Minute))}, presenceRun(t0, 210)...)

	blocks := sessionizer.Derive(events, nil, cfg, resolver.Rules{})
	if len(blocks) != 2 {
		t.Fatalf("blocks = %+v", blocks)
	}
	ex := Block(Input{Events: events, Block: blocks[1], Config: cfg})

	if !ex.Stale || ex.MaxAge != 3*time.Hour || ex.MaxAgeSource != "git" {
		t.Errorf("stale = %v, limit = %v from %q", ex.Stale, ex.MaxAge, ex.MaxAgeSource)
	}
	if !ex.ConfirmedAt.Equal(t0.Add(20*time.Minute)) || !ex.MaxAgeFrom.Equal(t0) {
		t.Errorf("confirmed at %v, limit counted from %v", ex.ConfirmedAt, ex.MaxAgeFrom)
	}
}
