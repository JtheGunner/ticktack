package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"time"

	"cloud.google.com/go/civil"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/render"
	"github.com/JtheGunner/ticktack/internal/review"
)

// runReviewAll reviews every past day that still waits for the user, oldest
// first. Today is left out because it is not finished.
func runReviewAll(ctx context.Context, deps reviewDeps) error {
	cfg, err := deps.LoadConfig()
	if err != nil {
		return err
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.Local
	}
	st, err := deps.OpenStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	opts := suggestionOptions(ctx, deps, cfg, st)
	days, err := openDays(ctx, st, cfg, civilDayOf(deps.Now(), loc))
	if err != nil {
		return err
	}
	say := func(s render.Status, text string) { _, _ = fmt.Fprintln(deps.Out, deps.Render.Gutter(s, text)) }
	if len(days) == 0 {
		say(render.StatusInfo, msgReviewAllNothingOpen)
		return nil
	}
	in := bufio.NewScanner(deps.In)
	var errs []error
	for i, day := range days {
		session, err := review.NewSession(ctx, st, cfg, day, deps.Now, opts...)
		if err != nil {
			err = fmt.Errorf("%s: %w", day, err)
			say(render.StatusFail, SanitizeForTerminal(err.Error()))
			errs = append(errs, err)
			continue
		}
		_, _ = fmt.Fprintln(deps.Out)
		say(render.StatusInfo, fmt.Sprintf(msgReviewAllDay, i+1, len(days)))
		r := &reviewRun{ctx: ctx, s: session, out: deps.Out, render: deps.Render, in: in, loc: loc, day: day, all: true}
		next, err := r.loop()
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		if !next {
			break
		}
	}
	confirmed, err := st.ConfirmedDays(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	if len(confirmed) > 0 {
		say(render.StatusGo, msgReviewAllNextStep)
	}
	return errors.Join(errs...)
}

// openDays returns the days before today that wait for a review: they have an
// item that is unassigned or not confirmed, or a total above the cap that was
// not acknowledged. Archived days cannot be derived any more, and a day booked
// without any confirmation was booked by the autopilot.
func openDays(ctx context.Context, st reviewStore, cfg config.Config, today civil.Date) ([]civil.Date, error) {
	first, found, err := st.EarliestEventAt(ctx)
	if err != nil || !found {
		return nil, err
	}
	var out []civil.Date
	for day := civilDayOf(first, cfg.Location); day.Before(today); day = day.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		_, archived, err := st.ArchivedDay(ctx, day.String())
		if err != nil {
			return nil, err
		}
		if archived {
			continue
		}
		confirmations, err := st.Confirmations(ctx, day.String())
		if err != nil {
			return nil, err
		}
		if len(confirmations) == 0 {
			booked, err := st.LedgerRowsForDate(ctx, day.String())
			if err != nil {
				return nil, err
			}
			if len(booked) > 0 {
				continue
			}
		}
		pending, err := review.Pending(ctx, st, cfg, day)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", day, err)
		}
		if pending {
			out = append(out, day)
		}
	}
	return out, nil
}
