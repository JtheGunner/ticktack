package review

import (
	"context"
	"errors"
	"testing"
	"time"

	"cloud.google.com/go/civil"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/event"
	"github.com/JtheGunner/ticktack/internal/resolver"
	"github.com/JtheGunner/ticktack/internal/store"
)

const suggestRepo = "/work/app"

// suggestNow is the clock of the suggestion sessions: the window reaches back
// 29 days from its date.
var suggestNow = time.Date(2026, 1, 31, 20, 0, 0, 0, time.UTC)

// past describes one hour of work some days before suggestNow.
type past struct {
	daysAgo int
	// hour is the start hour, 9 when zero.
	hour int
	// repo defaults to suggestRepo, branch to "spike".
	repo, branch string
	// ticket is assigned by a reassign override; empty leaves the derivation.
	ticket      string
	discard     bool
	unconfirmed bool
}

func (p past) start() time.Time {
	hour := p.hour
	if hour == 0 {
		hour = 9
	}
	return time.Date(suggestNow.Year(), suggestNow.Month(), suggestNow.Day()-p.daysAgo, hour, 0, 0, 0, time.UTC)
}

// seedHistory stores the events and overrides of all blocks first and then
// confirms the items of every day that has a block to be confirmed.
func seedHistory(t *testing.T, st *store.Store, cfg config.Config, blocks []past) {
	t.Helper()
	ctx := context.Background()
	for _, p := range blocks {
		repo, branch := p.repo, p.branch
		if repo == "" {
			repo = suggestRepo
		}
		if branch == "" {
			branch = "spike"
		}
		start := p.start()
		seedContext(t, st, start, 60, repo, branch)
		if p.ticket == "" && !p.discard {
			continue
		}
		o := event.Override{Start: start, End: start.Add(time.Hour), Ticket: p.ticket, Kind: event.OverrideReassign}
		if p.discard {
			o.Kind = event.OverrideDiscard
		}
		if err := st.AddOverride(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range blocks {
		if !p.unconfirmed {
			confirmDay(t, st, cfg, civil.DateOf(p.start()), blocks)
		}
	}
}

// confirmDay confirms every assigned item of day, except the tickets that only
// unconfirmed blocks of that day carry.
func confirmDay(t *testing.T, st *store.Store, cfg config.Config, day civil.Date, blocks []past) {
	t.Helper()
	ctx := context.Background()
	skip := map[string]bool{}
	for _, p := range blocks {
		if p.unconfirmed && civil.DateOf(p.start()) == day {
			skip[p.ticket] = true
		}
	}
	d, err := LoadDay(ctx, st, cfg, day)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range d.Items {
		if it.Ticket == "" || skip[it.Ticket] {
			continue
		}
		c := store.Confirmation{Day: day.String(), Issue: it.Ticket, Type: itemType(it), Minutes: it.Minutes, ConfirmedAt: suggestNow}
		if err := st.Confirm(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
}

func suggestSession(t *testing.T, st *store.Store, cfg config.Config) *Session {
	t.Helper()
	s, err := NewSession(context.Background(), st, cfg, civil.DateOf(suggestNow), func() time.Time { return suggestNow })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func suggestionsOf(t *testing.T, s *Session) []RuleSuggestion {
	t.Helper()
	got, err := s.RuleSuggestions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// threeDays is a consistent history, three confirmed days on ABC-7, plus extra.
func threeDays(extra ...past) []past {
	return append([]past{
		{daysAgo: 1, ticket: "ABC-7"},
		{daysAgo: 2, ticket: "ABC-7"},
		{daysAgo: 3, ticket: "ABC-7"},
	}, extra...)
}

func defaultIssueConfig() config.Config {
	cfg := testConfig()
	cfg.DefaultIssue = &config.DefaultIssue{Project: "OPS"}
	return cfg
}

func configWithRule(repo string) config.Config {
	cfg := testConfig()
	cfg.Rules = []config.Rule{ruleFor(repo, "ABC-1")}
	return cfg
}

func TestRuleSuggestionsNeedAConsistentConfirmedHistory(t *testing.T) {
	want := []RuleSuggestion{{Number: 1, Repo: suggestRepo, Ticket: "ABC-7", Days: 3}}
	tests := []struct {
		name string
		// cfg is testConfig when nil.
		cfg     func() config.Config
		history []past
		learned []store.LearnedRule
		reject  []store.RejectedRuleSuggestion
		want    []RuleSuggestion
	}{
		{name: "three confirmed days on one ticket", history: threeDays(), want: want},
		{name: "two days are not enough", history: threeDays()[:2]},
		{name: "two blocks on one day are one day", history: []past{
			{daysAgo: 1, ticket: "ABC-7"}, {daysAgo: 1, hour: 11, ticket: "ABC-7"}, {daysAgo: 2, ticket: "ABC-7"},
		}},
		{name: "another ticket on a fourth day is inconsistent",
			history: threeDays(past{daysAgo: 4, ticket: "ABC-8"})},
		{name: "another ticket on the same day is inconsistent",
			history: threeDays(past{daysAgo: 1, hour: 11, ticket: "ABC-8"})},
		{name: "unconfirmed time counts neither way",
			history: threeDays(past{daysAgo: 4, ticket: "ABC-8", unconfirmed: true}), want: want},
		{name: "an unconfirmed day does not count",
			history: append(threeDays()[:2], past{daysAgo: 3, ticket: "ABC-7", unconfirmed: true})},
		{name: "discarded time counts neither way",
			history: threeDays(past{daysAgo: 1, hour: 11, discard: true}), want: want},
		{name: "a discarded day does not count",
			history: append(threeDays()[:2], past{daysAgo: 3, discard: true})},
		{name: "time with a ticket in the branch counts neither way",
			history: threeDays(past{daysAgo: 4, branch: "feat/XYZ-1"}), want: want},
		{name: "time with a ticket in the branch is no basis", history: []past{
			{daysAgo: 1, branch: "feat/ABC-7"}, {daysAgo: 2, branch: "feat/ABC-7"}, {daysAgo: 3, branch: "feat/ABC-7"},
		}},
		{name: "the oldest day of the window and today count", history: []past{
			{daysAgo: 29, ticket: "ABC-7"}, {daysAgo: 2, ticket: "ABC-7"}, {daysAgo: 0, hour: 7, ticket: "ABC-7"},
		}, want: want},
		{name: "a day before the window does not count", history: []past{
			{daysAgo: 30, ticket: "ABC-7"}, {daysAgo: 2, ticket: "ABC-7"}, {daysAgo: 1, ticket: "ABC-7"},
		}},
		{name: "a config rule for the repo",
			cfg: func() config.Config { return configWithRule(suggestRepo) }, history: threeDays()},
		{name: "a config rule for a parent folder",
			cfg: func() config.Config { return configWithRule("/work") }, history: threeDays()},
		{name: "a config rule for a similar path does not count",
			cfg: func() config.Config { return configWithRule("/work/ap") }, history: threeDays(), want: want},
		{name: "a learned rule for another branch of the repo", history: threeDays(),
			learned: []store.LearnedRule{{Repo: suggestRepo, BranchPattern: "other", Ticket: "ABC-1"}}},
		{name: "a rejected pair stays away", history: threeDays(),
			reject: []store.RejectedRuleSuggestion{{Repo: suggestRepo, Ticket: "ABC-7"}}},
		{name: "another ticket may be suggested after a rejection", history: threeDays(),
			reject: []store.RejectedRuleSuggestion{{Repo: suggestRepo, Ticket: "ABC-8"}}, want: want},
		{name: "time moved off the default task", cfg: defaultIssueConfig, history: threeDays(), want: want},
		{name: "time that stayed on the default task creates nothing", cfg: defaultIssueConfig,
			history: []past{{daysAgo: 1}, {daysAgo: 2}, {daysAgo: 3}}},
		{name: "time that stayed on the default task counts against", cfg: defaultIssueConfig,
			history: threeDays(past{daysAgo: 4})},
		{name: "one suggestion per repo, most days first",
			history: threeDays(
				past{daysAgo: 1, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
				past{daysAgo: 2, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
				past{daysAgo: 3, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
				past{daysAgo: 4, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
			),
			want: []RuleSuggestion{
				{Number: 1, Repo: "/work/lib", Ticket: "LIB-1", Days: 4},
				{Number: 2, Repo: suggestRepo, Ticket: "ABC-7", Days: 3},
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st := openStore(t)
			ctx := context.Background()
			cfg := testConfig()
			if tc.cfg != nil {
				cfg = tc.cfg()
			}
			seedHistory(t, st, cfg, tc.history)
			for _, r := range tc.learned {
				if _, err := st.AddLearnedRule(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			for _, r := range tc.reject {
				if err := st.RejectRuleSuggestion(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			got := suggestionsOf(t, suggestSession(t, st, cfg))
			if len(got) != len(tc.want) {
				t.Fatalf("suggestions = %+v, want %+v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("suggestion %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestRuleSuggestionsSkipArchivedDays(t *testing.T) {
	st := openStore(t)
	cfg := testConfig()
	seedHistory(t, st, cfg, threeDays())
	day := time.Date(2026, 1, 28, 0, 0, 0, 0, time.UTC)
	req := store.ArchiveRequest{Day: "2026-01-28", From: day, To: day.Add(24 * time.Hour), ArchivedAt: suggestNow}
	if _, err := st.ArchiveDay(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := suggestionsOf(t, suggestSession(t, st, cfg)); len(got) != 0 {
		t.Fatalf("suggestions = %+v", got)
	}
}

func TestRuleSuggestionsAreComputedOncePerSession(t *testing.T) {
	st := openStore(t)
	cfg := testConfig()
	seedHistory(t, st, cfg, threeDays()[:2])
	s := suggestSession(t, st, cfg)
	if got := suggestionsOf(t, s); len(got) != 0 {
		t.Fatalf("suggestions = %+v", got)
	}
	seedHistory(t, st, cfg, threeDays()[2:])
	if got := suggestionsOf(t, s); len(got) != 0 {
		t.Fatalf("history was read again: %+v", got)
	}
}

func TestRuleSuggestionsChangeNothingByThemselves(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	cfg := testConfig()
	seedHistory(t, st, cfg, threeDays(past{daysAgo: 0, unconfirmed: true}))
	s := suggestSession(t, st, cfg)
	if got := suggestionsOf(t, s); len(got) != 1 {
		t.Fatalf("suggestions = %+v", got)
	}
	if e := s.Entries()[0]; e.Kind != KindUnassigned {
		t.Fatalf("entry = %+v", e)
	}
	if _, err := s.ConfirmAll(ctx); err != nil {
		t.Fatal(err)
	}
	rules, err := st.LearnedRules(ctx)
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules = %+v err=%v", rules, err)
	}
	if got := suggestionsOf(t, s); len(got) != 1 {
		t.Fatalf("confirm all must leave the suggestion open: %+v", got)
	}
}

func TestAcceptRuleSuggestionCreatesALearnedRule(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	cfg := testConfig()
	seedHistory(t, st, cfg, threeDays(past{daysAgo: 0, unconfirmed: true}))
	before := allOverrides(t, st)
	s := suggestSession(t, st, cfg)

	for _, n := range []int{0, 2} {
		if _, err := s.AcceptRuleSuggestion(ctx, n); !errors.Is(err, ErrNoSuchRuleSuggestion) {
			t.Errorf("accept %d: err = %v", n, err)
		}
	}
	rule, err := s.AcceptRuleSuggestion(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if rule.ID == 0 || rule.Repo != suggestRepo || rule.BranchPattern != "" || rule.Ticket != "ABC-7" {
		t.Fatalf("rule = %+v", rule)
	}
	if e := s.Entries()[0]; e.Ticket != "ABC-7" || e.Tier != resolver.TierLearned {
		t.Errorf("view not re-derived: %+v", e)
	}
	if got := suggestionsOf(t, s); len(got) != 0 {
		t.Errorf("suggestion still open: %+v", got)
	}
	if _, err := s.AcceptRuleSuggestion(ctx, 1); !errors.Is(err, ErrNoSuchRuleSuggestion) {
		t.Errorf("accepting twice: err = %v", err)
	}
	if after := allOverrides(t, st); len(after) != len(before) {
		t.Errorf("overrides changed: %d -> %d", len(before), len(after))
	}
	changes, err := st.RuleChanges(ctx)
	if err != nil || len(changes) != 0 {
		t.Errorf("rule changes = %+v err=%v", changes, err)
	}
	records, err := st.ReviewRecords(ctx)
	if err != nil || len(records) != 1 || records[0].Corrections != 0 {
		t.Errorf("review records = %+v err=%v", records, err)
	}
}

func TestAcceptRuleSuggestionAppliesRetroactively(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	cfg := testConfig()
	// Four days ago an unassigned hour sits next to a confirmed hour of ABC-7;
	// the rule moves it to ABC-7 and the confirmation goes stale.
	seedHistory(t, st, cfg, threeDays(
		past{daysAgo: 4, ticket: "ABC-7"},
		past{daysAgo: 4, hour: 11, unconfirmed: true},
	))
	day := civil.DateOf(suggestNow).AddDays(-4)
	items, err := ConfirmedItems(ctx, st, cfg, day)
	if err != nil || len(items) != 1 {
		t.Fatalf("confirmed before = %+v err=%v", items, err)
	}
	if _, err := suggestSession(t, st, cfg).AcceptRuleSuggestion(ctx, 1); err != nil {
		t.Fatal(err)
	}
	items, err = ConfirmedItems(ctx, st, cfg, day)
	if err != nil || len(items) != 0 {
		t.Fatalf("confirmed after = %+v err=%v", items, err)
	}
}

func TestRejectRuleSuggestionIsRemembered(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	cfg := testConfig()
	seedHistory(t, st, cfg, threeDays(
		past{daysAgo: 1, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
		past{daysAgo: 2, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
		past{daysAgo: 3, hour: 11, repo: "/work/lib", ticket: "LIB-1"},
	))
	s := suggestSession(t, st, cfg)
	if got := suggestionsOf(t, s); len(got) != 2 {
		t.Fatalf("suggestions = %+v", got)
	}
	if _, err := s.RejectRuleSuggestion(ctx, 3); !errors.Is(err, ErrNoSuchRuleSuggestion) {
		t.Errorf("err = %v", err)
	}
	rejected, err := s.RejectRuleSuggestion(ctx, 1)
	if err != nil || rejected.Repo != suggestRepo || rejected.Ticket != "ABC-7" {
		t.Fatalf("rejected = %+v err=%v", rejected, err)
	}
	// The numbers stay, so a second answer cannot hit another suggestion.
	if got := suggestionsOf(t, s); len(got) != 1 || got[0].Number != 2 || got[0].Repo != "/work/lib" {
		t.Fatalf("open = %+v", got)
	}
	if got := suggestionsOf(t, suggestSession(t, st, cfg)); len(got) != 1 || got[0].Repo != "/work/lib" {
		t.Fatalf("next session = %+v", got)
	}
	rules, err := st.LearnedRules(ctx)
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules = %+v err=%v", rules, err)
	}
}

func TestRememberClosesTheSuggestionOfTheRepo(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	cfg := testConfig()
	seedHistory(t, st, cfg, threeDays(past{daysAgo: 0, unconfirmed: true}))
	s := suggestSession(t, st, cfg)
	if got := suggestionsOf(t, s); len(got) != 1 {
		t.Fatalf("suggestions = %+v", got)
	}
	if err := s.Reassign(ctx, 1, "ABC-9"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := suggestionsOf(t, s); len(got) != 0 {
		t.Fatalf("suggestions = %+v", got)
	}
}

func allOverrides(t *testing.T, st *store.Store) []event.Override {
	t.Helper()
	got, err := st.Overrides(context.Background(), suggestNow.AddDate(0, 0, -60), suggestNow.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	return got
}
