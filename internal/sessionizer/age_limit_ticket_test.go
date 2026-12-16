package sessionizer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/resolver"
)

const (
	ideApp  = "com.example.ide"
	termApp = "com.example.term"
)

var testedAgeLimits = []time.Duration{
	30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 0,
}

// front returns one presence sample per minute in [from, to) with app in front.
func front(app string, from, to float64) []event.Event {
	var out []event.Event
	for m := from; m < to; m++ {
		out = append(out, event.Event{At: at(m), Kind: event.KindPresence, App: app})
	}
	return out
}

// ideHint is a title hint of the IDE; it applies while the IDE is in front.
func ideHint(m float64, ticket string) event.Event {
	e := titleEvent(m, "/r/ide", ticket)
	e.App = ideApp
	return e
}

func ageLimitConfig(limit time.Duration) Config {
	cfg := testConfig()
	cfg.MinBlock = 10 * time.Minute
	cfg.ContextMaxAge = limit
	return cfg
}

// alternatingDay has one title hint of AAA-1 early on and a terminal on BBB-2
// that is confirmed regularly, with the focus jumping between the two once the
// hint is more than two hours old.
func alternatingDay() []event.Event {
	terminal := []event.Event{}
	for _, m := range []float64{0, 60, 120, 156, 168, 240} {
		terminal = append(terminal, ctx(m, "/r/term", "feat/BBB-2-work"))
	}
	return join(
		[]event.Event{ideHint(0, "AAA-1")},
		terminal,
		front(ideApp, 0, 5), front(termApp, 5, 150),
		front(ideApp, 150, 156), front(termApp, 156, 162), front(ideApp, 162, 168), front(termApp, 168, 200),
		front(ideApp, 200, 240), front(termApp, 240, 246), front(ideApp, 246, 286),
	)
}

// ticketPerMinute maps every minute covered by a block to its ticket.
func ticketPerMinute(blocks []Block) map[time.Time]string {
	out := map[time.Time]string{}
	for _, b := range blocks {
		for m := b.Start; m.Before(b.End); m = m.Add(time.Minute) {
			out[m] = b.Ticket
		}
	}
	return out
}

func assertSameTickets(t *testing.T, want, got []Block, limit time.Duration) {
	t.Helper()
	wantTickets, gotTickets := ticketPerMinute(want), ticketPerMinute(got)
	if len(wantTickets) != len(gotTickets) {
		t.Errorf("limit %v covers %d minutes, want %d", limit, len(gotTickets), len(wantTickets))
	}
	for m, ticket := range wantTickets {
		if gotTickets[m] != ticket {
			t.Errorf("limit %v: minute %v has ticket %q, want %q", limit, m.Sub(base), gotTickets[m], ticket)
			return
		}
	}
}

func TestDeriveTicketDoesNotDependOnTheAgeLimit(t *testing.T) {
	events := alternatingDay()
	want := Derive(events, nil, ageLimitConfig(config.DefaultContextMaxAge), resolver.Rules{})
	for _, limit := range testedAgeLimits {
		assertSameTickets(t, want, Derive(events, nil, ageLimitConfig(limit), resolver.Rules{}), limit)
	}
}

// The limit still decides the tier: a longer one turns stale minutes into
// confirmed ones, a shorter one turns confirmed minutes into suggestions.
func TestDeriveAgeLimitDecidesOnlyTheTier(t *testing.T) {
	events := alternatingDay()
	sure := func(limit time.Duration) time.Duration {
		var sum time.Duration
		for _, b := range Derive(events, nil, ageLimitConfig(limit), resolver.Rules{}) {
			if b.Tier == resolver.TierExplicit || b.Tier == resolver.TierRule {
				sum += b.Duration()
			}
		}
		return sum
	}
	short, def, long := sure(30*time.Minute), sure(2*time.Hour), sure(8*time.Hour)
	if short >= def || def >= long {
		t.Errorf("sure time = %v (30m), %v (2h), %v (8h), want it to grow with the limit", short, def, long)
	}
}

// A short block folded into stale context is confirmed time again only when a
// longer limit makes its surroundings confirmed.
func TestDeriveFoldedTimeTakesTheTierOfTheConfiguredLimit(t *testing.T) {
	events := join(
		[]event.Event{ideHint(0, "AAA-1"), ctx(150, "/r/term", "feat/BBB-2-work")},
		front(ideApp, 130, 150), front(termApp, 150, 156), front(ideApp, 156, 176),
	)

	assertBlocks(t, Derive(events, nil, ageLimitConfig(2*time.Hour), resolver.Rules{}), []wantBlock{
		{130, 156, "AAA-1", resolver.TierSuggested, "context unconfirmed for 2h10m"},
		{156, 175, "AAA-1", resolver.TierSuggested, "context unconfirmed for 2h36m"},
	})
	assertBlocks(t, Derive(events, nil, ageLimitConfig(8*time.Hour), resolver.Rules{}), []wantBlock{
		{130, 175, "AAA-1", resolver.TierExplicit, ""},
	})
}

// A neutral app is never confirmed time, whatever the limit is.
func TestDeriveLongerLimitDoesNotConfirmNeutralTime(t *testing.T) {
	events := join(
		[]event.Event{ctx(0, "/r/a", "AAA-1-work")},
		front(termApp, 130, 160), front("com.example.chat", 160, 166),
	)
	cfg := ageLimitConfig(8 * time.Hour)
	cfg.AppClasses = map[string]config.AppClass{"com.example.chat": config.ClassNeutral}

	for _, b := range Derive(events, nil, cfg, resolver.Rules{}) {
		if b.End.After(at(160)) && b.Tier != resolver.TierSuggested {
			t.Errorf("neutral time in block %+v, want tier suggested", b)
		}
	}
}

// With a shorter limit a short stale stretch stays a suggestion of its own and
// does not pull the confirmed time around it down.
func TestDeriveShorterLimitKeepsConfirmedNeighboursConfirmed(t *testing.T) {
	events := join(
		[]event.Event{ctx(0, "/r/a", "AAA-1-work"), ctx(36, "/r/a", "AAA-1-work")},
		front(termApp, 0, 66),
	)

	assertBlocks(t, Derive(events, nil, ageLimitConfig(30*time.Minute), resolver.Rules{}), []wantBlock{
		{0, 30, "AAA-1", resolver.TierExplicit, ""},
		{30, 36, "AAA-1", resolver.TierSuggested, "context unconfirmed for 30m"},
		{36, 65, "AAA-1", resolver.TierExplicit, ""},
	})
}

// Every recorded day keeps its tickets, whatever the age limit is.
func TestReplayFixturesKeepTheirTicketsUnderEveryAgeLimit(t *testing.T) {
	inputs, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range inputs {
		if strings.HasSuffix(input, ".expected.json") {
			continue
		}
		t.Run(filepath.Base(input), func(t *testing.T) {
			raw, err := os.ReadFile(input)
			if err != nil {
				t.Fatal(err)
			}
			var fx fixture
			if err := json.Unmarshal(raw, &fx); err != nil {
				t.Fatalf("decode fixture: %v", err)
			}
			derive := func(limit time.Duration) []Block {
				cfg := Config{
					GapThreshold:  parseDuration(t, fx.Config.GapThreshold),
					IdleThreshold: parseDuration(t, fx.Config.IdleThreshold),
					MinBlock:      parseDuration(t, fx.Config.MinBlock),
					ContextMaxAge: limit,
					AppClasses:    fx.Config.AppClasses,
				}
				return Derive(fx.Events, fx.Overrides, cfg, resolver.Rules{Repos: fx.Rules.Repos})
			}
			want := derive(config.DefaultContextMaxAge)
			for _, limit := range testedAgeLimits {
				assertSameTickets(t, want, derive(limit), limit)
			}
		})
	}
}

// Time that folding lowered to tier rule takes the tier of the block it is
// merged into afterwards, as long as no limit left it unconfirmed.
func TestDeriveFoldedTimeMergesIntoItsConfirmedNeighbour(t *testing.T) {
	rules := resolver.Rules{Repos: []resolver.RepoRule{{Repo: "/r/other", Ticket: "BBB-2"}}}
	events := join(
		[]event.Event{ctx(0, "/r/a", "AAA-1-y"), ctx(3, "/r/other", "main"), ctx(6, "/r/a", "AAA-1-y"), ctx(9, "/r/a", "AAA-1-x")},
		front(termApp, 0, 41),
	)

	assertBlocks(t, Derive(events, nil, ageLimitConfig(2*time.Hour), rules), []wantBlock{
		{0, 40, "AAA-1", resolver.TierExplicit, ""},
	})
}
