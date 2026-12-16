package sessionizer

import (
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/resolver"
)

func sourceLimits(limits map[string]time.Duration) Config {
	cfg := agedConfig(nil)
	cfg.ContextMaxAgeBySource = limits
	return cfg
}

func fromSource(source string, m float64) event.Event {
	e := ctx(m, "/r/a", "AAA-1-work")
	e.Source = source
	return e
}

func TestDeriveContextAgeLimitPerSource(t *testing.T) {
	limits := map[string]time.Duration{"git": 3 * time.Hour, "shell": 30 * time.Minute, "title": 0}
	tests := []struct {
		name   string
		events []event.Event
		// sureUntil is the minute from which the time is only suggested.
		sureUntil float64
	}{
		{name: "a longer limit for its source", events: []event.Event{fromSource("git", 0)}, sureUntil: 180},
		{name: "a shorter limit for its source", events: []event.Event{fromSource("shell", 0)}, sureUntil: 30},
		{name: "a source without an entry uses the general limit", events: []event.Event{fromSource("scan", 0)}, sureUntil: 120},
		{name: "a zero entry turns the limit off", events: []event.Event{fromSource("title", 0)}, sureUntil: 240},
		{
			name:      "a later confirmation with a shorter limit does not cut a longer one",
			events:    []event.Event{fromSource("git", 0), fromSource("shell", 100)},
			sureUntil: 180,
		},
		{
			name:      "a later confirmation can extend",
			events:    []event.Event{fromSource("git", 0), fromSource("shell", 170)},
			sureUntil: 200,
		},
		{
			name:      "another source extends the context it confirms",
			events:    []event.Event{fromSource("shell", 0), fromSource("git", 20)},
			sureUntil: 200,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := Derive(join(tt.events, presence(0, 240, 1)), nil, sourceLimits(limits), resolver.Rules{})
			var sure time.Duration
			for _, b := range blocks {
				if b.Ticket != "AAA-1" {
					t.Errorf("block %+v, want ticket AAA-1", b)
				}
				if b.Tier == resolver.TierExplicit {
					sure += b.Duration()
				}
			}
			if want := time.Duration(tt.sureUntil) * time.Minute; sure != want {
				t.Errorf("sure time = %v, want %v: %+v", sure, want, blocks)
			}
		})
	}
}

func TestDeriveTicketDoesNotDependOnPerSourceLimits(t *testing.T) {
	events := alternatingDay()
	want := Derive(events, nil, ageLimitConfig(config.DefaultContextMaxAge), resolver.Rules{})
	for _, limits := range []map[string]time.Duration{
		{"title": 8 * time.Hour},
		{"title": 0, "git": 0},
		{"git": 10 * time.Minute},
		{"title": 30 * time.Minute, "git": 8 * time.Hour},
	} {
		cfg := ageLimitConfig(config.DefaultContextMaxAge)
		cfg.ContextMaxAgeBySource = limits
		assertSameTickets(t, want, Derive(events, nil, cfg, resolver.Rules{}), 0)
	}
}

func TestStaleLimitNamesTheSourceThatHoldsTheContext(t *testing.T) {
	cfg := sourceLimits(map[string]time.Duration{"git": 3 * time.Hour})
	events := []event.Event{fromSource("git", 0), fromSource("shell", 20)}
	d, ok := ContextAt(events, resolver.Rules{}, at(20))
	if !ok {
		t.Fatal("no context")
	}
	stale, ok := cfg.StaleFrom(d)
	if !ok || !stale.Equal(at(180)) {
		t.Errorf("stale from %v (%v), want %v", stale, ok, at(180))
	}
	got := cfg.StaleLimit(d)
	want := AgeLimit{Limit: 3 * time.Hour, Source: "git", ConfirmedAt: at(0)}
	if got != want {
		t.Errorf("limit = %+v, want %+v", got, want)
	}
}

// A repository-only title hint confirms the git context while its app is in
// front. That confirmation stays with the context when a shell prompt follows,
// whatever app is in front by then.
func TestDeriveTitleConfirmationOutlivesLaterEvents(t *testing.T) {
	hint := titleEvent(10, "/r/a", "")
	hint.App = ideApp
	prompt := func(m float64) event.Event { return fromSource("shell", m) }
	for _, promptApp := range []string{termApp, ideApp} {
		t.Run(promptApp, func(t *testing.T) {
			events := join(
				[]event.Event{prompt(0), hint, prompt(20)},
				front(termApp, 0, 5), front(ideApp, 5, 15), front(promptApp, 15, 241),
			)
			cfg := sourceLimits(map[string]time.Duration{"title": 6 * time.Hour})

			assertBlocks(t, Derive(events, nil, cfg, resolver.Rules{}), []wantBlock{
				{0, 240, "AAA-1", resolver.TierExplicit, ""},
			})
		})
	}
}

// A title hint seen before the branch changed says nothing about the new one.
func TestDeriveTitleConfirmationDoesNotReachALaterBranch(t *testing.T) {
	hint := titleEvent(10, "/r/a", "")
	hint.App = ideApp
	other := ctx(20, "/r/a", "AAA-2-work")
	other.Source = "shell"
	events := join([]event.Event{fromSource("shell", 0), hint, other}, front(ideApp, 0, 241))
	cfg := sourceLimits(map[string]time.Duration{"title": 6 * time.Hour, "shell": 30 * time.Minute})

	assertBlocks(t, Derive(events, nil, cfg, resolver.Rules{}), []wantBlock{
		{0, 20, "AAA-1", resolver.TierExplicit, ""},
		{20, 50, "AAA-2", resolver.TierExplicit, ""},
		{50, 240, "AAA-2", resolver.TierSuggested, "context unconfirmed for 30m"},
	})
}
