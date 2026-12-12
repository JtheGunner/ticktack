package store

import (
	"context"
	"fmt"
	"time"
)

// RejectedRuleSuggestion is a rule suggestion the user turned down: time in
// Repo is not to be suggested for Ticket again.
type RejectedRuleSuggestion struct {
	Repo       string
	Ticket     string
	RejectedAt time.Time
}

// RejectRuleSuggestion remembers a rejection for good. Rejecting the same repo
// and ticket again keeps the first time.
func (s *Store) RejectRuleSuggestion(ctx context.Context, r RejectedRuleSuggestion) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO rejected_rule_suggestions (repo, ticket, rejected_at) VALUES (?, ?, ?)`,
		r.Repo, r.Ticket, r.RejectedAt.UTC().UnixNano())
	if err != nil {
		return fmt.Errorf("reject rule suggestion: %w", err)
	}
	return nil
}

// RejectedRuleSuggestions returns all rejections ordered by repo and ticket.
func (s *Store) RejectedRuleSuggestions(ctx context.Context) ([]RejectedRuleSuggestion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT repo, ticket, rejected_at FROM rejected_rule_suggestions ORDER BY repo, ticket`)
	if err != nil {
		return nil, fmt.Errorf("query rejected rule suggestions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RejectedRuleSuggestion
	for rows.Next() {
		var r RejectedRuleSuggestion
		var at int64
		if err := rows.Scan(&r.Repo, &r.Ticket, &at); err != nil {
			return nil, fmt.Errorf("scan rejected rule suggestion: %w", err)
		}
		r.RejectedAt = time.Unix(0, at).UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rejected rule suggestions: %w", err)
	}
	return out, nil
}
