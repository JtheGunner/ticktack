package sessionizer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/resolver"
)

// TestReplayIDETitleHintBeforeAndAfter compares ide_title_hint.json without
// and with its title events: what the automatic mapping of an IDE project name
// to a repository changes for long IDE work without a shell prompt.
//
// The fixture is synthetic and anonymised. It models an assumed cause of the
// reported day (about 90 minutes left suggested while an IDE was in front); it
// is not a measurement on real data.
func TestReplayIDETitleHintBeforeAndAfter(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "ide_title_hint.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	cfg := Config{
		GapThreshold:  parseDuration(t, fx.Config.GapThreshold),
		IdleThreshold: parseDuration(t, fx.Config.IdleThreshold),
		MinBlock:      parseDuration(t, fx.Config.MinBlock),
		ContextMaxAge: parseDuration(t, fx.Config.ContextMaxAge),
	}
	timeByTier := func(events []event.Event) map[resolver.Tier]time.Duration {
		total := map[resolver.Tier]time.Duration{}
		for _, b := range Derive(events, nil, cfg, resolver.Rules{}) {
			total[b.Tier] += b.End.Sub(b.Start)
		}
		for tier := range total {
			total[tier] = total[tier].Round(time.Minute)
		}
		return total
	}
	withoutTitle := slices.DeleteFunc(slices.Clone(fx.Events), func(e event.Event) bool { return e.Source == TitleSource })

	before, after := timeByTier(withoutTitle), timeByTier(fx.Events)

	if before[resolver.TierExplicit] != 2*time.Hour || before[resolver.TierSuggested] != 88*time.Minute {
		t.Errorf("before = %v, want 2h explicit and 88m suggested", before)
	}
	if after[resolver.TierExplicit] != 208*time.Minute || after[resolver.TierSuggested] != 0 {
		t.Errorf("after = %v, want 208m explicit and nothing suggested", after)
	}
}
