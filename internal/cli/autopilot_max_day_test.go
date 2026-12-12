package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/auto"
	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/store"
)

// withMaxDay sets [auto] autopilot_max_day and turns the daily cap off, so
// only the autopilot's own limit can stop a day.
func withMaxDay(deps syncDeps, maxDay time.Duration) syncDeps {
	load := deps.LoadConfig
	deps.LoadConfig = func() (config.Config, string, error) {
		cfg, path, err := load()
		cfg.Auto.AutopilotMaxDay = maxDay
		cfg.DailyCapDisabled = true
		return cfg, path, err
	}
	return deps
}

// withMaxDayAndCap sets both limits.
func withMaxDayAndCap(deps syncDeps, maxDay, dailyCap time.Duration) syncDeps {
	load := withMaxDay(deps, maxDay).LoadConfig
	deps.LoadConfig = func() (config.Config, string, error) {
		cfg, path, err := load()
		cfg.DailyCapDisabled = false
		cfg.DailyCap = dailyCap
		return cfg, path, err
	}
	return deps
}

func lastDigest(t *testing.T, deps syncDeps) store.Digest {
	t.Helper()
	var last store.Digest
	withStore(t, deps, func(ctx context.Context, st *store.Store) {
		d, _, err := st.LastDigest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		last = d
	})
	return last
}

// The day of neutralDeps has 180 minutes, 60 of them without a ticket.
func TestAutopilotMaxDay(t *testing.T) {
	tests := []struct {
		name       string
		maxDay     time.Duration
		wantBooked bool
	}{
		{"not set books any length", 0, true},
		{"below the limit", 4 * time.Hour, true},
		{"exactly the limit", 3 * time.Hour, true},
		{"above the limit counts time without a ticket", 2*time.Hour + 45*time.Minute, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, prov := neutralDeps(t)
			deps = withMaxDay(deps, tt.maxDay)
			consentTo(t, deps, "GEN")
			out, err := runAutopilotByHand(t, deps, "", false)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if booked := len(prov.items) > 0; booked != tt.wantBooked {
				t.Fatalf("booked = %v, want %v\n%s", booked, tt.wantBooked, out)
			}
			if !tt.wantBooked && (len(prov.calls) != 0 || len(prov.created) != 0) {
				t.Fatalf("a day above the limit was touched: calls %v created %v", prov.calls, prov.created)
			}
		})
	}
}

func TestAutopilotJobStoresOneDigestForADayAboveTheLimit(t *testing.T) {
	deps, prov := neutralDeps(t)
	deps = withMaxDay(deps, 2*time.Hour)
	failOnSink(t, &deps)
	runAutopilotJobTwice(t, deps, false)
	runAutopilotJobTwice(t, deps, false)
	digest := lastDigest(t, deps)
	if digest.ID != 1 {
		t.Fatalf("last digest id = %d, want exactly one stored digest", digest.ID)
	}
	for _, want := range []string{
		auto.ReasonOverMaxDay, "Day total 3h ", "autopilot_max_day", "of 2h:",
		"`ticktack review --day 2026-01-05`", "`ticktack sync --day 2026-01-05`",
	} {
		if !strings.Contains(digest.Text, want) {
			t.Errorf("digest lacks %q:\n%s", want, digest.Text)
		}
	}
	if strings.Contains(digest.Text, "held") || len(prov.calls) != 0 {
		t.Errorf("calls %v, digest:\n%s", prov.calls, digest.Text)
	}
}

func TestAutopilotNamesItsOwnLimitForADayAlsoAboveTheDailyCap(t *testing.T) {
	deps, _ := neutralDeps(t)
	deps = withMaxDayAndCap(deps, 2*time.Hour, time.Hour)
	failOnSink(t, &deps)
	out, err := runAutopilotByHand(t, deps, "", false)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "autopilot_max_day") || strings.Contains(out, "daily cap") {
		t.Fatalf("output must name the new limit only:\n%s", out)
	}
	if lastDigest(t, deps).ID == 0 {
		t.Errorf("a day above the new limit needs a digest")
	}
}

func TestAutopilotDailyCapStillAppliesBelowTheOwnLimit(t *testing.T) {
	deps, prov := neutralDeps(t)
	deps = withMaxDayAndCap(deps, 8*time.Hour, 2*time.Hour)
	out, err := runAutopilotByHand(t, deps, "", false)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(prov.calls) != 0 || !strings.Contains(out, auto.ReasonOverCap) {
		t.Fatalf("calls %v\n%s", prov.calls, out)
	}
	// As before, a capped day alone stores no digest in the background pass.
	if lastDigest(t, deps).ID != 0 {
		t.Errorf("the daily cap behaviour changed: a digest was stored")
	}
}

func TestAutopilotKeepsExistingBookingsOfADayAboveTheLimit(t *testing.T) {
	deps, prov := neutralDeps(t)
	prov.existing["GEN"] = "GEN-5"
	if out, err := runAutopilotByHand(t, deps, "", false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	calls := len(prov.calls)
	// The ticket of the seeded hour changes, which would delete and create.
	overrideSeededHour(t, deps, "XYZ-9", false)
	deps = withMaxDay(deps, time.Hour)
	failOnSink(t, &deps)
	if out, err := runAutopilotByHand(t, deps, "", false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(prov.calls) != calls || len(prov.items) != 2 {
		t.Fatalf("existing bookings changed: %v %v", prov.calls, prov.items)
	}
}

func TestAutopilotMaxDayAppliesToTheExplicitDay(t *testing.T) {
	tests := []struct {
		name   string
		dryRun bool
		manual bool
	}{
		{"unreviewed day", false, false},
		{"day the user confirmed", false, true},
		{"dry run", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, rec := autopilotDeps(t, 7)
			deps = withMaxDay(deps, 30*time.Minute)
			if tt.manual {
				confirmDay(t, deps)
			}
			failOnSink(t, &deps)
			out, err := runAutopilotByHand(t, deps, "2026-01-05", tt.dryRun)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if len(rec.calls) != 0 || !strings.Contains(out, "autopilot_max_day") {
				t.Fatalf("calls %v\n%s", rec.calls, out)
			}
		})
	}
}

func TestAutoDayAboveTheLimitKeepsTheHold(t *testing.T) {
	deps, rec := autopilotDeps(t, 7)
	deps = withMaxDay(deps, 30*time.Minute)
	withStore(t, deps, func(ctx context.Context, st *store.Store) {
		if err := st.HoldDay(ctx, "2026-01-05", deps.Now()); err != nil {
			t.Fatal(err)
		}
	})
	if out, err := runAutopilotByHand(t, deps, "2026-01-05", false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if held := heldDays(t, deps); len(held) != 1 || len(rec.calls) != 0 {
		t.Fatalf("an undone day that was not booked must stay held: %v %v", held, rec.calls)
	}
}

func TestGatedModeIgnoresAutopilotMaxDay(t *testing.T) {
	deps, rec := autoTestDeps(t, true, 1)
	deps = withMaxDay(deps, 30*time.Minute)
	seedCleanDays(t, deps, 1)
	out, err := runAutoFor(t, deps)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, ok := rec.items["ABC-1/1"]; !ok {
		t.Fatalf("gated mode must book the day: %v\n%s", rec.items, out)
	}
}

func TestADayAboveTheLimitIsReviewedAndSyncedAsUsual(t *testing.T) {
	deps, rec := autopilotDeps(t, 7)
	deps = withMaxDay(deps, 30*time.Minute)
	if out, err := runAutopilotByHand(t, deps, "", false); err != nil || len(rec.calls) != 0 {
		t.Fatalf("err %v calls %v\n%s", err, rec.calls, out)
	}
	// Review and sync run with the limit set: neither asks for or refuses
	// anything because of it.
	confirmDay(t, deps)
	stdout, stderr, err := execCommand(t, deps, "sync", "--day", "2026-01-05")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, stdout, stderr)
	}
	if rec.items["ABC-1/1"].Minutes != 60 {
		t.Fatalf("items = %v\n%s", rec.items, stdout)
	}
	// The day is the user's now, so a later pass leaves it alone.
	calls := len(rec.calls)
	if out, err := runAutopilotByHand(t, deps, "", false); err != nil || len(rec.calls) != calls {
		t.Fatalf("err %v calls %v\n%s", err, rec.calls, out)
	}
}
