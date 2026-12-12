package auto

import (
	"strings"
	"time"

	"cloud.google.com/go/civil"

	"github.com/JtheGunner/ticktack/internal/ledger"
	"github.com/JtheGunner/ticktack/internal/resolver"
	"github.com/JtheGunner/ticktack/internal/sessionizer"
)

// DigestEntry is one line of the digest. Status is the ledger action
// (created, updated, recovered, deleted, skipped, failed, not-sent, or a
// dry-run plan).
type DigestEntry struct {
	Ticket  string
	Date    civil.Date
	Minutes int
	Tier    resolver.Tier
	Status  string
	Reason  string
	// Neutral marks time booked on the standard task as uncertain; From says
	// where it came from.
	Neutral bool
	From    []Origin
}

// Digest summarises one auto run: every item that was booked, updated,
// deleted or skipped, with totals.
type Digest struct {
	Day     civil.Date
	DryRun  bool
	Entries []DigestEntry

	Created, Updated, Recovered, Repaired, Deleted, Skipped, Failed, NotSent int
	// BookedMinutes is the sum of minutes of created, updated, recovered and
	// repaired items.
	BookedMinutes int
	CapExceeded   bool
	TotalMinutes  int
	CapMinutes    int
	// MaxDay is the autopilot's own limit when the day total is above it, else
	// zero.
	MaxDay time.Duration
}

// Changed reports whether the run created, updated, recovered, repaired or
// deleted anything, so that "ticktack undo" has something to revert.
func (d Digest) Changed() bool { return d.Created+d.Updated+d.Recovered+d.Repaired+d.Deleted > 0 }

// BuildDigest merges the selection with the ledger report. Every ledger
// outcome becomes an entry with the tier of its item; every item the
// selection skipped is listed with its reason. A booking the run deleted has
// no item any more, so its entry carries the ticket of its key and no tier.
func BuildDigest(day civil.Date, sel Selection, report ledger.Report, dryRun bool) Digest {
	d := Digest{
		Day: day, DryRun: dryRun,
		Created: report.Created, Updated: report.Updated, Recovered: report.Recovered,
		Repaired: report.Repaired, Deleted: report.Deleted,
		Skipped: report.Skipped + len(sel.Skipped), Failed: report.Failed, NotSent: report.NotSent,
		CapExceeded: sel.CapExceeded, TotalMinutes: sel.TotalMinutes, CapMinutes: sel.CapMinutes,
		MaxDay: sel.MaxDay,
	}
	booked := map[string]Entry{}
	for _, e := range sel.Book {
		booked[key(e.Item)] = e
	}
	for _, r := range report.Items {
		entry := DigestEntry{Minutes: r.Minutes, Status: string(r.Action), Reason: r.Reason}
		if e, ok := booked[r.Key]; ok {
			entry.Ticket, entry.Date, entry.Tier = e.Item.Ticket, e.Item.Date, e.Tier
			entry.Neutral, entry.From = e.Neutral, e.From
		} else {
			entry.Ticket, _, _ = strings.Cut(r.Key, ":"+day.String()+":")
			entry.Date = day
		}
		if r.Error != "" {
			entry.Reason = r.Error
		}
		d.Entries = append(d.Entries, entry)
		switch r.Action {
		case ledger.ActionCreated, ledger.ActionUpdated, ledger.ActionRecovered, ledger.ActionRepaired:
			d.BookedMinutes += r.Minutes
		}
	}
	for _, e := range sel.Skipped {
		d.Entries = append(d.Entries, DigestEntry{
			Ticket: e.Item.Ticket, Date: e.Item.Date, Minutes: e.Item.Minutes,
			Tier: e.Tier, Status: string(ledger.ActionSkipped), Reason: e.Reason,
			Neutral: e.Neutral, From: e.From,
		})
	}
	return d
}

func key(it sessionizer.DayItem) string {
	typ := it.Type
	if typ == "" {
		typ = sessionizer.DefaultWorkItemType
	}
	return ledger.Key(it.Ticket, it.Date.String(), typ)
}
