package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/store"
)

// suggestionDeps has three confirmed days on which time in /work/app was
// assigned to ABC-7, and today, January 9, with unassigned time in that repo.
func suggestionDeps(t *testing.T, input string) (reviewDeps, *store.Store, *bytes.Buffer) {
	t.Helper()
	deps, st, out := reviewTestDeps(t, input)
	ctx := context.Background()
	if err := st.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	for _, day := range []int{5, 6, 7, 9} {
		start := time.Date(2026, 1, day, 9, 0, 0, 0, time.UTC)
		events := []event.Event{{At: start, Source: "test", Kind: event.KindContext, Repo: "/work/app", Branch: "spike"}}
		for i := 0; i <= 60; i++ {
			events = append(events, event.Event{At: start.Add(time.Duration(i) * time.Minute), Source: "test", Kind: event.KindPresence})
		}
		if err := st.AppendBatch(ctx, events); err != nil {
			t.Fatal(err)
		}
		if day == 9 {
			continue
		}
		o := event.Override{Start: start, End: start.Add(time.Hour), Ticket: "ABC-7", Kind: event.OverrideReassign}
		if err := st.AddOverride(ctx, o); err != nil {
			t.Fatal(err)
		}
		c := store.Confirmation{Day: start.Format(dayLayout), Issue: "ABC-7", Type: "Development", Minutes: 60, ConfirmedAt: start}
		if err := st.Confirm(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	deps.Now = func() time.Time { return time.Date(2026, 1, 9, 20, 0, 0, 0, time.UTC) }
	return deps, st, out
}

const suggestionLine = "1) /work/app -> ABC-7 (3 days)"

func TestReviewShowsAndAcceptsARuleSuggestion(t *testing.T) {
	deps, st, out := suggestionDeps(t, "m 1\nq\n")
	if err := runReview(context.Background(), deps, "2026-01-09"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Rule suggestions", "m <n>", "x <n>", suggestionLine, "Learned rule #1"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, suggestionLine); n != 1 {
		t.Errorf("suggestion shown %d times, want 1 (gone after m):\n%s", n, got)
	}
	rules, err := st.LearnedRules(context.Background())
	if err != nil || len(rules) != 1 || rules[0].Repo != "/work/app" || rules[0].BranchPattern != "" || rules[0].Ticket != "ABC-7" {
		t.Fatalf("rules = %+v err=%v", rules, err)
	}
}

func TestReviewRejectsARuleSuggestionForGood(t *testing.T) {
	deps, st, out := suggestionDeps(t, "x 1\nq\n")
	ctx := context.Background()
	if err := runReview(ctx, deps, "2026-01-09"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "will not be suggested again") {
		t.Errorf("no rejection message:\n%s", got)
	}
	out.Reset()
	deps.In = strings.NewReader("q\n")
	if err := runReview(ctx, deps, "2026-01-09"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "Rule suggestions") {
		t.Errorf("rejected suggestion shown again:\n%s", got)
	}
	rules, err := st.LearnedRules(ctx)
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules = %+v err=%v", rules, err)
	}
}

func TestReviewRuleSuggestionUsageAndConfirmAll(t *testing.T) {
	deps, st, out := suggestionDeps(t, "m\nx one\nm 7\ny\nq\n")
	if err := runReview(context.Background(), deps, "2026-01-09"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Usage: m <n>", "Usage: x <n>", "no such rule suggestion: 7"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, suggestionLine); n != 2 {
		t.Errorf("suggestion shown %d times, want 2 (open after y):\n%s", n, got)
	}
	rules, err := st.LearnedRules(context.Background())
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules = %+v err=%v", rules, err)
	}
}

func TestReviewShowsRuleSuggestionsOnADayWithoutTime(t *testing.T) {
	deps, _, out := suggestionDeps(t, "q\n")
	if err := runReview(context.Background(), deps, "2026-01-02"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"No time recorded for 2026-01-02", suggestionLine} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestReviewAllShowsRuleSuggestions(t *testing.T) {
	deps, _, out := suggestionDeps(t, "q\n")
	deps.Now = func() time.Time { return time.Date(2026, 1, 10, 20, 0, 0, 0, time.UTC) }
	if err := runReviewAll(context.Background(), deps); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Review for 2026-01-09", suggestionLine} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}
