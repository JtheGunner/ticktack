package sessionizer

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/JtheGunner/ticktack/internal/resolver"
)

// staleReasonPrefix starts the reason of a block whose context outlived the
// age limit; the age follows.
const staleReasonPrefix = "context unconfirmed for "

// staleFrom returns the moment from which the context of the step is stale.
// ok is false when the step never goes stale: it carries no context, or it is
// automatic context and the age limit is off.
func (s contextStep) staleFrom(cfg Config) (time.Time, bool) {
	return staleFrom(cfg, s.confirmedAt, s.confirmed, s.manualTicket != "")
}

// confirmations is the latest time each event source set or confirmed a
// context. It is never changed in place: steps share it.
type confirmations map[string]time.Time

// with returns the confirmations of c and o together.
func (c confirmations) with(o confirmations) confirmations {
	out := maps.Clone(c)
	if out == nil {
		out = confirmations{}
	}
	for source, at := range o {
		out[source] = maxTime(out[source], at)
	}
	return out
}

// latest is the time of the last confirmation by any source, zero when there
// is none.
func (c confirmations) latest() time.Time {
	var last time.Time
	for _, at := range c {
		last = maxTime(last, at)
	}
	return last
}

// keep adds the confirmations of the source s replaces when both name the
// same context, so a later confirmation never shortens an earlier one.
func (s *contextSource) keep(previous contextSource) {
	if previous.ok && previous.signal == s.signal {
		s.confirmed = previous.confirmed.with(s.confirmed)
	}
}

// AgeLimit is the age limit that decides when an automatic context goes
// stale, and the confirmation it counts from.
type AgeLimit struct {
	Limit time.Duration
	// Source names the entry of Config.ContextMaxAgeBySource that applies; it
	// is empty when the general ContextMaxAge does.
	Source      string
	ConfirmedAt time.Time
}

// expiry returns the limit under which the confirmations hold longest. ok is
// false when one of them never expires or there is none.
func (c Config) expiry(confirmed confirmations) (AgeLimit, bool) {
	var best AgeLimit
	// Sorted, so equal expiry times always name the same source.
	for _, source := range slices.Sorted(maps.Keys(confirmed)) {
		next := AgeLimit{Limit: c.ContextMaxAge, ConfirmedAt: confirmed[source]}
		if limit, ok := c.ContextMaxAgeBySource[source]; ok {
			next.Limit, next.Source = limit, source
		}
		if next.Limit <= 0 {
			return AgeLimit{}, false
		}
		if best.Limit == 0 || next.ConfirmedAt.Add(next.Limit).After(best.ConfirmedAt.Add(best.Limit)) {
			best = next
		}
	}
	return best, best.Limit > 0
}

// staleFrom is the single rule for when context goes stale: automatic context
// its age limit after a confirmation (the latest such end over the sources
// that confirmed it), a manual pin at the end of the calendar day it was set
// on. The two are independent: a limit of zero switches off the limit for
// automatic context only.
func staleFrom(cfg Config, confirmedAt time.Time, confirmed confirmations, pinned bool) (time.Time, bool) {
	cfg = cfg.withDefaults()
	if confirmedAt.IsZero() {
		return time.Time{}, false
	}
	if pinned {
		local := confirmedAt.In(cfg.Location)
		return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, cfg.Location), true
	}
	held, ok := cfg.expiry(confirmed)
	if !ok {
		return time.Time{}, false
	}
	return held.ConfirmedAt.Add(held.Limit), true
}

// StaleFrom returns the moment from which Derive treats the context of d as
// stale under c, and whether there is such a moment at all.
func (c Config) StaleFrom(d ContextDecision) (time.Time, bool) {
	return staleFrom(c, d.ConfirmedAt, d.confirmed, d.ManualTicket != "")
}

// StaleLimit is the age limit behind StaleFrom for the automatic context of d.
// It is zero when that context never goes stale.
func (c Config) StaleLimit(d ContextDecision) AgeLimit {
	held, _ := c.withDefaults().expiry(d.confirmed)
	return held
}

// StaleAttribution is the attribution of time under context that has been
// unconfirmed for age: the ticket stays as a suggestion and the reason names
// the age. An attribution without a ticket, or one that is already no more
// than a suggestion, is returned unchanged.
func StaleAttribution(a resolver.Attribution, age time.Duration) resolver.Attribution {
	if a.Ticket == "" || a.Tier == resolver.TierSuggested || a.Tier == resolver.TierUnknown {
		return a
	}
	return resolver.Attribution{Ticket: a.Ticket, Tier: resolver.TierSuggested, Reason: StaleReason(age)}
}

// NeutralAppReason is the block reason of time spent in a neutral app: the
// ticket of the context stays, as a suggestion. It deliberately does not start
// with the stale prefix, so such time is never counted as carried.
const NeutralAppReason = "foreground app class neutral"

// NeutralAppAttribution is the attribution of time in a neutral app: the
// ticket stays as a suggestion with NeutralAppReason. An attribution without a
// ticket, or one that is already no more than a suggestion (stale context
// keeps its own reason), is returned unchanged.
func NeutralAppAttribution(a resolver.Attribution) resolver.Attribution {
	if a.Ticket == "" || a.Tier == resolver.TierSuggested || a.Tier == resolver.TierUnknown {
		return a
	}
	return resolver.Attribution{Ticket: a.Ticket, Tier: resolver.TierSuggested, Reason: NeutralAppReason}
}

// StaleReason is the block reason for context unconfirmed for age. The age is
// cut to whole minutes.
func StaleReason(age time.Duration) string {
	return staleReasonPrefix + FormatAge(age)
}

// FormatAge renders a context age or age limit in whole hours and minutes.
func FormatAge(age time.Duration) string {
	minutes := int(age / time.Minute)
	hours, rest := minutes/60, minutes%60
	switch {
	case minutes < 1:
		return "under 1m"
	case hours == 0:
		return fmt.Sprintf("%dm", rest)
	case rest == 0:
		return fmt.Sprintf("%dh", hours)
	default:
		return fmt.Sprintf("%dh%dm", hours, rest)
	}
}
