package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/sink"
	"github.com/JtheGunner/ticktack/internal/store"
)

// seedWorkDay records one hour of presence on ticket for the January 2026 day.
func seedWorkDay(t *testing.T, st *store.Store, day int, ticket string) {
	t.Helper()
	ctx := context.Background()
	start := time.Date(2026, 1, day, 9, 0, 0, 0, time.UTC)
	if err := st.Append(ctx, event.Event{At: start, Source: "test", Kind: event.KindContext, Ticket: ticket}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 60; i++ {
		e := event.Event{At: start.Add(time.Duration(i) * time.Minute), Source: "test", Kind: event.KindPresence}
		if err := st.Append(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
}

func onStore(t *testing.T, deps syncDeps, do func(st *store.Store)) {
	t.Helper()
	st, err := deps.OpenStore()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	do(st)
}

// syncAllDeps has work on January 5 (ABC-1), 6 (ABC-2) and 7 (ABC-3); today
// is January 10.
func syncAllDeps(t *testing.T) (syncDeps, *recordingSink) {
	t.Helper()
	deps, rec := syncTestDeps(t)
	deps.Now = func() time.Time { return time.Date(2026, 1, 10, 20, 0, 0, 0, time.UTC) }
	onStore(t, deps, func(st *store.Store) {
		seedWorkDay(t, st, 6, "ABC-2")
		seedWorkDay(t, st, 7, "ABC-3")
	})
	return deps, rec
}

// reviewDay runs one review session on day with the given actions.
func reviewDay(t *testing.T, deps syncDeps, day string, actions ...string) {
	t.Helper()
	cfg, _, err := deps.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	onStore(t, deps, func(st *store.Store) {
		rd := reviewDeps{
			OpenStore:  func() (reviewStore, error) { return nopCloseStore{st}, nil },
			LoadConfig: func() (config.Config, error) { return cfg, nil },
			Now:        deps.Now,
			In:         strings.NewReader(strings.Join(append(actions, "q"), "\n") + "\n"),
			Out:        &bytes.Buffer{},
		}
		if err := runReview(context.Background(), rd, day); err != nil {
			t.Fatal(err)
		}
	})
}

func mutatingCalls(calls []string) []string {
	var out []string
	for _, c := range calls {
		if c == "create" || c == "update" || c == "delete" {
			out = append(out, c)
		}
	}
	return out
}

func TestSyncAllBooksEveryConfirmedDayOnce(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")

	out, _, err := execCommand(t, deps, "sync", "--all")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ABC-1:2026-01-05:Development", "ABC-2:2026-01-06:Development", "Created 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ABC-3") || len(rec.items) != 2 {
		t.Fatalf("unconfirmed day booked, items=%d:\n%s", len(rec.items), out)
	}

	rec.calls = nil
	out, _, err = execCommand(t, deps, "sync", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if got := mutatingCalls(rec.calls); len(got) != 0 {
		t.Fatalf("second run changed something: %v", got)
	}
	if strings.Contains(out, "ABC-1:") || !strings.Contains(out, "Skipped 2") {
		t.Fatalf("unchanged days must only be counted:\n%s", out)
	}
}

func TestSyncAllDryRunPlansEveryDayAndChangesNothing(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")

	out, _, err := execCommand(t, deps, "sync", "--all", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ABC-1:2026-01-05:Development", "ABC-2:2026-01-06:Development", "dry-run-would-create"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if got := mutatingCalls(rec.calls); len(got) != 0 {
		t.Fatalf("dry run changed something: %v", got)
	}
}

func TestSyncAllReportsCappedDayAndBooksTheRest(t *testing.T) {
	deps, rec := syncAllDeps(t)
	// January 5 gets a second hour, which puts only that day above the cap.
	onStore(t, deps, func(st *store.Store) {
		start := time.Date(2026, 1, 5, 14, 0, 0, 0, time.UTC)
		for i := 0; i <= 60; i++ {
			e := event.Event{At: start.Add(time.Duration(i) * time.Minute), Source: "test", Kind: event.KindPresence}
			if err := st.Append(context.Background(), e); err != nil {
				t.Fatal(err)
			}
		}
	})
	inner := deps.LoadConfig
	deps.LoadConfig = func() (config.Config, string, error) {
		cfg, path, err := inner()
		cfg.DailyCap = 90 * time.Minute
		return cfg, path, err
	}
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")

	out, _, err := execCommand(t, deps, "sync", "--all")
	if err == nil || !strings.Contains(out, "2026-01-05") || !strings.Contains(out, "daily cap") {
		t.Fatalf("capped day not reported, err=%v:\n%s", err, out)
	}
	if len(rec.items) != 1 || rec.items["ABC-2/1"].Issue != "ABC-2" {
		t.Fatalf("items = %+v", rec.items)
	}
}

// A reassigned booked day would be booked twice if only the new ticket were
// sent, so the whole day is left to `sync --day`.
func TestSyncAllSkipsDayWithStaleBooking(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	reviewDay(t, deps, "2026-01-05", "t 1 DEF-9", "y")
	reviewDay(t, deps, "2026-01-06", "y")
	rec.calls = nil

	out, _, err := execCommand(t, deps, "sync", "--all")
	if err == nil || !strings.Contains(out, "ticktack sync --day 2026-01-05") {
		t.Fatalf("stale day not reported, err=%v:\n%s", err, out)
	}
	if got := mutatingCalls(rec.calls); len(got) != 1 || got[0] != "create" {
		t.Fatalf("calls = %v, want only the create of January 6", got)
	}
	if _, booked := rec.items["ABC-1/1"]; !booked {
		t.Fatal("the old booking was deleted")
	}
	if _, booked := rec.items["DEF-9/1"]; booked {
		t.Fatal("the reassigned time was booked a second time")
	}
}

// A day the autopilot booked has no confirmations and is not visited.
func TestSyncAllLeavesDaysWithoutConfirmationAlone(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	onStore(t, deps, func(st *store.Store) {
		ctx := context.Background()
		run, err := st.BeginSyncRun(ctx, deps.Now())
		if err != nil {
			t.Fatal(err)
		}
		row := store.LedgerRow{Issue: "STD-1", Date: "2026-01-06", Type: "Development", WorkItemID: "STD-1/1", Minutes: 60, BookedAt: deps.Now()}
		entry := store.SyncEntry{Issue: "STD-1", Date: "2026-01-06", Type: "Development", Action: "created", WorkItemID: "STD-1/1", NewMinutes: 60}
		if err := st.RecordBooking(ctx, run, row, entry); err != nil {
			t.Fatal(err)
		}
	})

	out, _, err := execCommand(t, deps, "sync", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "2026-01-06") || len(mutatingCalls(rec.calls)) != 1 {
		t.Fatalf("unconfirmed day was touched, calls=%v:\n%s", rec.calls, out)
	}
}

func TestSyncAllSkipsArchivedDays(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")
	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	onStore(t, deps, func(st *store.Store) {
		from := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
		req := store.ArchiveRequest{Day: "2026-01-05", From: from, To: from.AddDate(0, 0, 1), ArchivedAt: deps.Now()}
		if _, err := st.ArchiveDay(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	})
	rec.calls = nil

	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	if got := mutatingCalls(rec.calls); len(got) != 0 || len(rec.items) != 2 {
		t.Fatalf("archived day changed: %v items=%d", got, len(rec.items))
	}
}

func TestSyncAllFailedItemDoesNotStopTheOthersAndFailsTheRun(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")
	rec.createFails = map[string]error{"ABC-1": errors.New("boom")}

	out, _, err := execCommand(t, deps, "sync", "--all")
	if err == nil || !strings.Contains(out, "boom") {
		t.Fatalf("failure not reported, err=%v:\n%s", err, out)
	}
	if _, booked := rec.items["ABC-2/1"]; !booked {
		t.Fatalf("items = %+v", rec.items)
	}
}

func TestSyncAllStopsWhenTheSinkCannotBeBuilt(t *testing.T) {
	deps, _ := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	deps.NewSink = func(config.Config, string) (sink.TimeSink, error) { return nil, errors.New("no token") }

	if _, _, err := execCommand(t, deps, "sync", "--all"); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Fatalf("err = %v", err)
	}
}

func TestSyncAllWithNothingConfirmed(t *testing.T) {
	deps, rec := syncAllDeps(t)
	out, _, err := execCommand(t, deps, "sync", "--all")
	if err != nil || !strings.Contains(out, "ticktack review --all") || len(rec.calls) != 0 {
		t.Fatalf("err=%v calls=%v:\n%s", err, rec.calls, out)
	}
}

func TestSyncAllRejectsDay(t *testing.T) {
	deps, _ := syncAllDeps(t)
	_, _, err := execCommand(t, deps, "sync", "--all", "--day", "2026-01-05")
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Fatalf("err = %v", err)
	}
}

func TestSyncAllUpdatesBookingWhoseTimeChanged(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	onStore(t, deps, func(st *store.Store) {
		start := time.Date(2026, 1, 5, 14, 0, 0, 0, time.UTC)
		for i := 0; i <= 30; i++ {
			e := event.Event{At: start.Add(time.Duration(i) * time.Minute), Source: "test", Kind: event.KindPresence}
			if err := st.Append(context.Background(), e); err != nil {
				t.Fatal(err)
			}
		}
	})
	reviewDay(t, deps, "2026-01-05", "y")
	rec.calls = nil

	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	if got := mutatingCalls(rec.calls); len(got) != 1 || got[0] != "update" {
		t.Fatalf("calls = %v, want one update", got)
	}
}

func TestSyncAllStopsAtTheFirstUnreachableError(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")
	rec.createFails = map[string]error{"ABC-1": sink.ErrUnreachable}

	out, _, err := execCommand(t, deps, "sync", "--all")
	if !errors.Is(err, sink.ErrUnreachable) || !strings.Contains(out, "not-sent") {
		t.Fatalf("run did not stop, err=%v:\n%s", err, out)
	}
	if len(rec.items) != 0 || len(mutatingCalls(rec.calls)) != 1 {
		t.Fatalf("calls = %v", rec.calls)
	}
}

func TestSyncAllBooksTheConfirmedCurrentDay(t *testing.T) {
	deps, rec := syncAllDeps(t)
	deps.Now = func() time.Time { return time.Date(2026, 1, 7, 20, 0, 0, 0, time.UTC) }
	reviewDay(t, deps, "2026-01-07", "y")

	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	if _, booked := rec.items["ABC-3/1"]; !booked {
		t.Fatalf("items = %+v", rec.items)
	}
}

func TestSyncAllDryRunReportsStaleDayWithoutDeletion(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	reviewDay(t, deps, "2026-01-05", "t 1 DEF-9", "y")
	rec.calls = nil

	out, _, err := execCommand(t, deps, "sync", "--all", "--dry-run")
	if !strings.Contains(out, "!  2026-01-05: not booked") {
		t.Errorf("a dry run shows a stale day as a warning:\n%s", out)
	}
	if err == nil || !strings.Contains(out, "ticktack sync --day 2026-01-05") || strings.Contains(out, "would-delete") {
		t.Fatalf("err=%v:\n%s", err, out)
	}
	if got := mutatingCalls(rec.calls); len(got) != 0 {
		t.Fatalf("dry run changed something: %v", got)
	}
}

// A repeated run only looks booked items up, so that lookup stops it too.
func TestSyncAllStopsWhenALookupOfABookedItemGetsNoAnswer(t *testing.T) {
	deps, rec := syncAllDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	reviewDay(t, deps, "2026-01-06", "y")
	if _, _, err := execCommand(t, deps, "sync", "--all"); err != nil {
		t.Fatal(err)
	}
	rec.calls, rec.existsErr = nil, sink.ErrUnreachable

	out, _, err := execCommand(t, deps, "sync", "--all")
	if !errors.Is(err, sink.ErrUnreachable) || !strings.Contains(out, "not-sent") || len(rec.calls) != 1 {
		t.Fatalf("run did not stop, calls=%v err=%v:\n%s", rec.calls, err, out)
	}
}

func TestSyncAllStopsWhenTheStandardTaskLookupGetsNoAnswer(t *testing.T) {
	deps, prov := standardTaskDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")
	prov.findErrs = map[string]error{"GEN": sink.ErrUnreachable}

	out, _, err := execCommand(t, deps, "sync", "--all")
	if !errors.Is(err, sink.ErrUnreachable) || !strings.Contains(out, "not-sent") || len(mutatingCalls(prov.calls)) != 0 {
		t.Fatalf("run did not stop, calls=%v err=%v:\n%s", prov.calls, err, out)
	}
}

func TestSyncAllDryRunNamesTheDayThatWaitsForAStandardTask(t *testing.T) {
	deps, _ := standardTaskDeps(t)
	reviewDay(t, deps, "2026-01-05", "y")

	out, _, err := execCommand(t, deps, "sync", "--all", "--dry-run")
	if err != nil || !strings.Contains(out, "2026-01-05: 1h for GEN would be booked") {
		t.Fatalf("err=%v:\n%s", err, out)
	}
}
