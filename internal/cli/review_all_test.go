package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/store"
)

// reviewAllDeps has work on January 5 (ABC-1), 6 (ABC-2), 7 (ABC-3) and on
// today, January 10 (ABC-4).
func reviewAllDeps(t *testing.T, input string) (reviewDeps, *store.Store, func() string) {
	t.Helper()
	deps, st, out := reviewTestDeps(t, input)
	deps.Now = func() time.Time { return time.Date(2026, 1, 10, 20, 0, 0, 0, time.UTC) }
	seedWorkDay(t, st, 6, "ABC-2")
	seedWorkDay(t, st, 7, "ABC-3")
	seedWorkDay(t, st, 10, "ABC-4")
	return deps, st, out.String
}

func confirmationCount(t *testing.T, st *store.Store, day string) int {
	t.Helper()
	confs, err := st.Confirmations(context.Background(), day)
	if err != nil {
		t.Fatal(err)
	}
	return len(confs)
}

func TestReviewAllWalksOpenDaysOldestFirst(t *testing.T) {
	deps, st, out := reviewAllDeps(t, "y\nn\nn\ny\nn\n")
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	got := out()
	first, second, third := strings.Index(got, "Review for 2026-01-05"), strings.Index(got, "Review for 2026-01-06"), strings.Index(got, "Review for 2026-01-07")
	if first < 0 || second < first || third < second {
		t.Fatalf("days missing or out of order:\n%s", got)
	}
	if strings.Contains(got, "Review for 2026-01-10") {
		t.Fatalf("today must not be offered:\n%s", got)
	}
	for _, want := range []string{"Day 1 of 3", "Day 3 of 3", "ticktack sync --all"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	for day, want := range map[string]int{"2026-01-05": 1, "2026-01-06": 0, "2026-01-07": 1} {
		if n := confirmationCount(t, st, day); n != want {
			t.Errorf("%s: %d confirmations, want %d", day, n, want)
		}
	}
}

func TestReviewAllQuitEndsTheRunAndKeepsConfirmations(t *testing.T) {
	for name, input := range map[string]string{"quit": "y\nq\ny\n", "end of input": "y\n"} {
		t.Run(name, func(t *testing.T) {
			deps, st, out := reviewAllDeps(t, input)
			if err := runReviewAll(context.Background(), deps); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out(), "Review for 2026-01-06") {
				t.Fatalf("run went on:\n%s", out())
			}
			if n := confirmationCount(t, st, "2026-01-05"); n != 1 {
				t.Fatalf("confirmations = %d", n)
			}
		})
	}
}

func TestReviewAllSkipsDaysThatAreNotOpen(t *testing.T) {
	deps, st, out := reviewAllDeps(t, "n\nn\nn\n")
	ctx := context.Background()
	// January 5 is confirmed, 6 was booked without confirmation (autopilot),
	// 7 is archived.
	cfg, err := deps.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	session := deps
	session.In = strings.NewReader("y\nq\n")
	session.LoadConfig = func() (config.Config, error) { return cfg, nil }
	if err := runReview(ctx, session, "2026-01-05"); err != nil {
		t.Fatal(err)
	}
	run, err := st.BeginSyncRun(ctx, deps.Now())
	if err != nil {
		t.Fatal(err)
	}
	row := store.LedgerRow{Issue: "ABC-2", Date: "2026-01-06", Type: "Development", WorkItemID: "ABC-2/1", Minutes: 60, BookedAt: deps.Now()}
	entry := store.SyncEntry{Issue: "ABC-2", Date: "2026-01-06", Type: "Development", Action: "created", WorkItemID: "ABC-2/1", NewMinutes: 60}
	if err := st.RecordBooking(ctx, run, row, entry); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	if _, err := st.ArchiveDay(ctx, store.ArchiveRequest{Day: "2026-01-07", From: from, To: from.AddDate(0, 0, 1), ArchivedAt: deps.Now()}); err != nil {
		t.Fatal(err)
	}
	before := len(out())

	if err := runReviewAll(ctx, deps); err != nil {
		t.Fatal(err)
	}
	got := out()[before:]
	if strings.Contains(got, "Review for") || !strings.Contains(got, "No past day is waiting for review") {
		t.Fatalf("output:\n%s", got)
	}
}

func TestReviewAllOffersCappedDayUntilAcknowledged(t *testing.T) {
	deps, _, out := reviewAllDeps(t, "y\nq\n")
	inner := deps.LoadConfig
	deps.LoadConfig = func() (config.Config, error) {
		cfg, err := inner()
		cfg.DailyCap = 30 * time.Minute
		return cfg, err
	}
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	before := len(out())
	deps.In = strings.NewReader("q\n")
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	if got := out()[before:]; !strings.Contains(got, "Review for 2026-01-05") {
		t.Fatalf("capped day no longer offered:\n%s", got)
	}
}

func TestReviewNextIsUnknownWithoutAll(t *testing.T) {
	deps, _, out := reviewAllDeps(t, "n\nq\n")
	if err := runReview(context.Background(), deps, "2026-01-05"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out(), "Unknown command") {
		t.Fatalf("output:\n%s", out())
	}
}

func TestReviewRejectsAllWithDay(t *testing.T) {
	root := NewRootCommand()
	root.SetArgs([]string{"review", "--all", "--day", "2026-01-05"})
	root.SetOut(&strings.Builder{})
	root.SetErr(&strings.Builder{})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Fatalf("err = %v", err)
	}
}

func TestReviewAllRepeatsTheDayHintAfterEveryRefresh(t *testing.T) {
	deps, _, out := reviewAllDeps(t, "y\nq\n")
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out(), "Day 1 of 3"); n != 2 {
		t.Fatalf("hint shown %d times:\n%s", n, out())
	}
}

func TestReviewAllNamesNoNextStepWithoutConfirmations(t *testing.T) {
	deps, _, out := reviewAllDeps(t, "y\nq\n")
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	before := len(out())
	deps.In = strings.NewReader("q\n")
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	if got := out()[before:]; strings.Contains(got, "ticktack sync --all") {
		t.Fatalf("nothing was confirmed:\n%s", got)
	}
}

func TestReviewHelpDescribesAll(t *testing.T) {
	long := newReviewCommand().Long
	for _, want := range []string{"--all", `"n"`, `"q"`} {
		if !strings.Contains(long, want) {
			t.Errorf("help missing %q:\n%s", want, long)
		}
	}
}

// bookWithoutConfirmation records a booking as the auto mode leaves it.
func bookWithoutConfirmation(t *testing.T, st *store.Store, day, issue string, minutes int, at time.Time) {
	t.Helper()
	ctx := context.Background()
	run, err := st.BeginSyncRun(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	id := issue + "/1"
	row := store.LedgerRow{Issue: issue, Date: day, Type: "Development", WorkItemID: id, Minutes: minutes, BookedAt: at}
	entry := store.SyncEntry{Issue: issue, Date: day, Type: "Development", Action: "created", WorkItemID: id, NewMinutes: minutes}
	if err := st.RecordBooking(ctx, run, row, entry); err != nil {
		t.Fatal(err)
	}
}

// The gated auto mode leaves uncertain time unbooked; that rest is still open.
func TestReviewAllOffersDayThatWasBookedOnlyInPart(t *testing.T) {
	deps, st, out := reviewAllDeps(t, "q\n")
	bookWithoutConfirmation(t, st, "2026-01-05", "ABC-1", 30, deps.Now())

	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out(), "Review for 2026-01-05") {
		t.Fatalf("day with unbooked time left out:\n%s", out())
	}
}

// brokenDayStore fails to read the overrides of one day.
type brokenDayStore struct {
	reviewStore
	day time.Time
}

func (b brokenDayStore) Overrides(ctx context.Context, from, to time.Time) ([]event.Override, error) {
	if from.Equal(b.day) {
		return nil, errors.New("broken day")
	}
	return b.reviewStore.Overrides(ctx, from, to)
}

func TestReviewAllReportsAnUnreadableDayAndShowsTheOthers(t *testing.T) {
	deps, st, out := reviewAllDeps(t, "n\nn\n")
	deps.OpenStore = func() (reviewStore, error) {
		return brokenDayStore{nopCloseStore{st}, time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)}, nil
	}

	err := runReviewAll(context.Background(), deps)
	if err == nil || !strings.Contains(err.Error(), "2026-01-06") {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"broken day", "Review for 2026-01-05", "Review for 2026-01-07"} {
		if !strings.Contains(out(), want) {
			t.Errorf("output missing %q:\n%s", want, out())
		}
	}
}

// A correction without a confirmation leaves the booked minutes equal to the
// day's total while the booking is on the wrong ticket.
func TestReviewAllOffersBookedDayTheUserCorrected(t *testing.T) {
	deps, st, out := reviewAllDeps(t, "t 1 DEF-9\nq\n")
	bookWithoutConfirmation(t, st, "2026-01-05", "ABC-1", 60, deps.Now())
	if err := runReview(context.Background(), deps, "2026-01-05"); err != nil {
		t.Fatal(err)
	}
	before := len(out())
	deps.In = strings.NewReader("q\n")

	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	if got := out()[before:]; !strings.Contains(got, "Review for 2026-01-05") {
		t.Fatalf("corrected day left out:\n%s", got)
	}
}

// The review log does not count corrections of unassigned time, which the
// autopilot books on the standard task.
func TestReviewAllOffersBookedDayWhoseUnassignedTimeWasCorrected(t *testing.T) {
	deps, st, out := repoOnlyDeps(t, "t 1 DEF-9\nq\n")
	deps.Now = func() time.Time { return time.Date(2026, 1, 10, 20, 0, 0, 0, time.UTC) }
	bookWithoutConfirmation(t, st, "2026-01-05", "STD-1", 60, deps.Now())
	if err := runReview(context.Background(), deps, "2026-01-05"); err != nil {
		t.Fatal(err)
	}
	before := out.Len()
	deps.In = strings.NewReader("q\n")

	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	if got := out.String()[before:]; !strings.Contains(got, "Review for 2026-01-05") {
		t.Fatalf("corrected day left out:\n%s", got)
	}
}
