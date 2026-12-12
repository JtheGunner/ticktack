package review

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"cloud.google.com/go/civil"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/localday"
	"github.com/JtheGunner/ticktack/internal/resolver"
	"github.com/JtheGunner/ticktack/internal/sessionizer"
	"github.com/JtheGunner/ticktack/internal/store"
)

// A rule is suggested for a repository only when its history is consistent:
// within the window, at least suggestionMinDays confirmed days have time in
// the repository and all of that time is on the same ticket.
const (
	// suggestionWindowDays is the number of calendar days, up to and including
	// today, the history is read from.
	suggestionWindowDays = 30
	suggestionMinDays    = 3
)

// ErrNoSuchRuleSuggestion is returned for a number without an open suggestion.
var ErrNoSuchRuleSuggestion = errors.New("no such rule suggestion")

// RuleSuggestion proposes a learned rule for a whole repository. It is a
// proposal only: nothing changes until the user accepts it.
type RuleSuggestion struct {
	// Number is what the user refers to. It stays the same for the session, so
	// an answer can never hit another suggestion than the one shown.
	Number int
	Repo   string
	Ticket string
	// Days is the number of confirmed days the suggestion rests on.
	Days int
}

// RuleSuggestions returns the open suggestions. The history is read once per
// session, on the first call; a failure is returned by that call only. A
// repository that has a rule by now is left out.
func (s *Session) RuleSuggestions(ctx context.Context) ([]RuleSuggestion, error) {
	if !s.historyRead {
		s.historyRead = true
		today := civil.DateOf(s.now().In(location(s.cfg)))
		found, err := suggestRules(ctx, s.st, s.cfg, today)
		if err != nil {
			return nil, err
		}
		s.suggestions = found
	}
	if len(s.suggestions) == 0 {
		return nil, nil
	}
	learned, err := s.st.LearnedRules(ctx)
	if err != nil {
		return nil, err
	}
	var open []RuleSuggestion
	for _, sug := range s.suggestions {
		if !hasRule(s.cfg, learned, sug.Repo) {
			open = append(open, sug)
		}
	}
	return open, nil
}

// AcceptRuleSuggestion writes the learned rule of suggestion n, for the whole
// repository. Like Remember it is not a correction. The rule applies to every
// derivation, past days included; an item whose minutes change loses its
// confirmation.
func (s *Session) AcceptRuleSuggestion(ctx context.Context, n int) (store.LearnedRule, error) {
	sug, err := s.openSuggestion(ctx, n)
	if err != nil {
		return store.LearnedRule{}, err
	}
	rule := store.LearnedRule{Repo: sug.Repo, Ticket: sug.Ticket, CreatedAt: s.now()}
	err = s.apply(ctx, false, nil, nil, func(tx store.Tx) error {
		var err error
		rule, err = tx.AddLearnedRule(ctx, rule)
		return err
	})
	if err != nil {
		return store.LearnedRule{}, err
	}
	return rule, nil
}

// RejectRuleSuggestion remembers that the repository of suggestion n is not to
// be suggested for its ticket again. The day itself does not change.
func (s *Session) RejectRuleSuggestion(ctx context.Context, n int) (RuleSuggestion, error) {
	sug, err := s.openSuggestion(ctx, n)
	if err != nil {
		return RuleSuggestion{}, err
	}
	rejection := store.RejectedRuleSuggestion{Repo: sug.Repo, Ticket: sug.Ticket, RejectedAt: s.now()}
	if err := s.st.InTx(ctx, func(tx store.Tx) error { return tx.RejectRuleSuggestion(ctx, rejection) }); err != nil {
		return RuleSuggestion{}, err
	}
	s.suggestions = slices.DeleteFunc(s.suggestions, func(o RuleSuggestion) bool { return o.Number == n })
	return sug, nil
}

func (s *Session) openSuggestion(ctx context.Context, n int) (RuleSuggestion, error) {
	open, err := s.RuleSuggestions(ctx)
	if err != nil {
		return RuleSuggestion{}, err
	}
	for _, sug := range open {
		if sug.Number == n {
			return sug, nil
		}
	}
	return RuleSuggestion{}, fmt.Errorf("%w: %d", ErrNoSuchRuleSuggestion, n)
}

// hasRule reports whether a config rule or a learned rule, with or without a
// branch, names repo or a folder above it.
func hasRule(cfg config.Config, learned []store.LearnedRule, repo string) bool {
	return slices.ContainsFunc(cfg.Rules, func(r config.Rule) bool { return resolver.RepoMatches(r.Repo, repo) }) ||
		slices.ContainsFunc(learned, func(r store.LearnedRule) bool { return resolver.RepoMatches(r.Repo, repo) })
}

// repoHistory is the confirmed, eligible time of one repository in the window.
type repoHistory struct {
	days    map[civil.Date]bool
	tickets map[string]bool
	// defaultTickets are the standard tasks time of the repository stayed on.
	defaultTickets map[string]bool
}

// suggestRules reads the window that ends on today and returns a suggestion for
// every repository with a consistent history that was not rejected, the
// best-founded first.
func suggestRules(ctx context.Context, st Store, cfg config.Config, today civil.Date) ([]RuleSuggestion, error) {
	history := map[string]*repoHistory{}
	for i := range suggestionWindowDays {
		if err := addDayHistory(ctx, st, cfg, today.AddDays(-i), history); err != nil {
			return nil, fmt.Errorf("%s: %w", today.AddDays(-i), err)
		}
	}
	rejections, err := st.RejectedRuleSuggestions(ctx)
	if err != nil {
		return nil, err
	}
	rejected := make(map[[2]string]bool, len(rejections))
	for _, r := range rejections {
		rejected[[2]string{r.Repo, r.Ticket}] = true
	}
	var out []RuleSuggestion
	for repo, h := range history {
		if len(h.days) < suggestionMinDays || len(h.tickets) != 1 {
			continue
		}
		for ticket := range h.tickets {
			// A rule must be one the user could add with map, and a rule for
			// the standard task the time lands on anyway would change nothing.
			if t, err := NormalizeTicket(cfg, ticket); err != nil || t != ticket {
				continue
			}
			if h.defaultTickets[ticket] || rejected[[2]string{repo, ticket}] {
				continue
			}
			out = append(out, RuleSuggestion{Repo: repo, Ticket: ticket, Days: len(h.days)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Days != out[j].Days {
			return out[i].Days > out[j].Days
		}
		return out[i].Repo < out[j].Repo
	})
	for i := range out {
		out[i].Number = i + 1
	}
	return out, nil
}

// addDayHistory adds the confirmed time of one day to history. Time assigned by
// an override has no repository, so the day is also derived without overrides
// and the two derivations are intersected. Only time where a learned rule would
// take effect is eligible.
func addDayHistory(ctx context.Context, st Store, cfg config.Config, day civil.Date, history map[string]*repoHistory) error {
	_, archived, err := st.ArchivedDay(ctx, day.String())
	if err != nil || archived {
		return err
	}
	confirmations, err := confirmedSet(ctx, st, day)
	if err != nil || len(confirmations) == 0 {
		return err
	}
	loc := location(cfg)
	from, to := localday.Bounds(day, loc)
	in, err := LoadDayInput(ctx, st, cfg, from, to)
	if err != nil {
		return err
	}
	confirmed := map[string]bool{}
	for _, it := range sessionizer.Aggregate(in.Blocks, sessionizer.RoundingConfigFrom(cfg), loc) {
		if it.Date == day && it.Ticket != "" && isConfirmed(confirmations, it) {
			confirmed[it.Ticket] = true
		}
	}
	for _, derived := range sessionizer.Derive(in.Events, nil, sessionizer.ConfigFrom(cfg), in.Rules) {
		repo := strings.TrimRight(derived.Repo, "/")
		onDefault := derived.Rule == resolver.RuleProjectDefault || derived.Rule == resolver.RuleGlobalDefault
		if !filepath.IsAbs(repo) || (!onDefault && derived.Rule != resolver.RuleNone) {
			continue
		}
		for _, final := range in.Blocks {
			if !confirmed[final.Ticket] || !minTime(derived.End, final.End).After(maxTime(derived.Start, final.Start)) {
				continue
			}
			h := history[repo]
			if h == nil {
				h = &repoHistory{days: map[civil.Date]bool{}, tickets: map[string]bool{}, defaultTickets: map[string]bool{}}
				history[repo] = h
			}
			h.days[day] = true
			h.tickets[final.Ticket] = true
			if onDefault && derived.Ticket == final.Ticket {
				h.defaultTickets[final.Ticket] = true
			}
		}
	}
	return nil
}
