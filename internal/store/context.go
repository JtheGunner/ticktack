package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/JtheGunner/ticktack/internal/event"
)

// CarrySources names the event sources CarriedContext tells apart. The store
// does not know the sessionizer, so the caller passes them in.
type CarrySources struct {
	// Manual is the source of manual switches.
	Manual string
	// AppHint is the source of window-title hints. A hint of that source
	// that names an app only applies while the app is frontmost, so it is
	// not carried.
	AppHint string
}

const (
	manualContextCondition = `source = ?`
	// automaticContextCondition matches a non-manual context event that
	// carries a signal and is not an app-bound hint.
	automaticContextCondition = `source <> ? AND (repo <> '' OR branch <> '' OR ticket <> '')
		 AND NOT (source = ? AND app <> '')`
)

// CarriedContext returns the context in effect just before a moment: the last
// manual context event and the last automatic context event with At < before,
// ordered by time. Either may be missing. Presence and gap events are never
// returned.
//
// The age limit of context can differ per source, so the automatic event comes
// with the latest event of every other source that named the same repository,
// branch and ticket since the automatic context last changed.
//
// The manual event is returned even when it clears the pin (empty ticket), so
// the caller can tell that no pin is in effect. The automatic event is the
// latest non-manual context event that carries a repo, branch or ticket and
// is not an app-bound hint.
func (s *Store) CarriedContext(ctx context.Context, before time.Time, src CarrySources) ([]event.Event, error) {
	limit := before.UTC().UnixNano()
	manual, hasManual, err := s.lastContext(ctx, manualContextCondition, limit, src.Manual)
	if err != nil {
		return nil, err
	}
	automatic, hasAutomatic, err := s.lastContext(ctx, automaticContextCondition, limit, src.Manual, src.AppHint)
	if err != nil {
		return nil, err
	}
	var out []event.Event
	if hasManual {
		out = append(out, manual)
	}
	if hasAutomatic {
		confirming, err := s.otherSources(ctx, automatic, limit, src)
		if err != nil {
			return nil, err
		}
		out = append(append(out, confirming...), automatic)
	}
	slices.SortFunc(out, func(a, b event.Event) int {
		if eventBefore(a, b) {
			return -1
		}
		if eventBefore(b, a) {
			return 1
		}
		return 0
	})
	return out, nil
}

func eventBefore(a, b event.Event) bool {
	if !a.At.Equal(b.At) {
		return a.At.Before(b.At)
	}
	return a.ID < b.ID
}

// otherSources returns, for every source but the one of last, its latest
// automatic context event that names the context of last and lies after the
// latest automatic event naming another one.
func (s *Store) otherSources(ctx context.Context, last event.Event, limit int64, src CarrySources) ([]event.Event, error) {
	changed, hasChanged, err := s.lastContext(ctx,
		automaticContextCondition+` AND (repo <> ? OR branch <> ? OR ticket <> ?)`,
		limit, src.Manual, src.AppHint, last.Repo, last.Branch, last.Ticket)
	if err != nil {
		return nil, err
	}
	var since int64 = math.MinInt64
	var sinceID int64
	if hasChanged {
		since, sinceID = changed.At.UnixNano(), changed.ID
	}
	seen := []any{last.Source}
	var out []event.Event
	for {
		condition := automaticContextCondition +
			` AND repo = ? AND branch = ? AND ticket = ? AND (at > ? OR (at = ? AND id > ?))` +
			` AND source NOT IN (?` + strings.Repeat(`, ?`, len(seen)-1) + `)`
		args := append([]any{src.Manual, src.AppHint, last.Repo, last.Branch, last.Ticket, since, since, sinceID}, seen...)
		e, found, err := s.lastContext(ctx, condition, limit, args...)
		if err != nil || !found {
			return out, err
		}
		out = append(out, e)
		seen = append(seen, e.Source)
	}
}

// lastContext returns the latest context event before limit that matches
// condition, which must be built from the constants and placeholders of this
// file and never from user input.
func (s *Store) lastContext(ctx context.Context, condition string, limit int64, args ...any) (event.Event, bool, error) {
	query := `SELECT id, at, source, kind, repo, branch, ticket, app, idle_seconds, COALESCE(dedup_key, '')
		 FROM events WHERE kind = ? AND at < ? AND ` + condition + `
		 ORDER BY at DESC, id DESC LIMIT 1`
	params := append([]any{string(event.KindContext), limit}, args...)
	var e event.Event
	var at int64
	var kind string
	err := s.db.QueryRowContext(ctx, query, params...).
		Scan(&e.ID, &at, &e.Source, &kind, &e.Repo, &e.Branch, &e.Ticket, &e.App, &e.IdleSeconds, &e.Key)
	if errors.Is(err, sql.ErrNoRows) {
		return event.Event{}, false, nil
	}
	if err != nil {
		return event.Event{}, false, fmt.Errorf("query carried context: %w", err)
	}
	e.At = time.Unix(0, at).UTC()
	e.Kind = event.Kind(kind)
	return e, true, nil
}
