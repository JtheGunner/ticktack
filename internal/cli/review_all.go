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
	days, unreadable, err := openDays(ctx, st, cfg, civilDayOf(deps.Now(), loc))
	if err != nil {
		return err
	}
	say := func(s render.Status, text string) { _, _ = fmt.Fprintln(deps.Out, deps.Render.Gutter(s, text)) }
	for _, err := range unreadable {
		say(render.StatusFail, SanitizeForTerminal(err.Error()))
	}
	if len(days) == 0 {
		if len(unreadable) == 0 {
			say(render.StatusInfo, msgReviewAllNothingOpen)
		}
		return errors.Join(unreadable...)
	}
	in := bufio.NewScanner(deps.In)
	errs := unreadable
	confirmed := 0
	for i, day := range days {
		session, err := review.NewSession(ctx, st, cfg, day, deps.Now, opts...)
		if err != nil {
			err = fmt.Errorf("%s: %w", day, err)
			say(render.StatusFail, SanitizeForTerminal(err.Error()))
			errs = append(errs, err)
			continue
		}
		_, _ = fmt.Fprintln(deps.Out)
		r := &reviewRun{ctx: ctx, s: session, out: deps.Out, render: deps.Render, in: in, loc: loc, day: day, all: true, hint: fmt.Sprintf(msgReviewAllDay, i+1, len(days))}
		next, err := r.loop()
		confirmed += session.Summary().Confirmed
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		if !next {
			break
		}
	}
	if confirmed > 0 {
		say(render.StatusGo, msgReviewAllNextStep)
	}
	return errors.Join(errs...)
}

// openDays returns the days before today that wait for a review: they have an
// item that is unassigned or not confirmed, or a total above the cap that was
// not acknowledged. Archived days cannot be derived any more, and a day whose
// whole time the auto mode booked needs no review. A day that cannot be read
// is returned in unreadable and does not stop the others.
func openDays(ctx context.Context, st reviewStore, cfg config.Config, today civil.Date) (days []civil.Date, unreadable []error, err error) {
	first, found, err := st.EarliestEventAt(ctx)
	if err != nil || !found {
		return nil, nil, err
	}
	for day := civilDayOf(first, cfg.Location); day.Before(today); day = day.AddDays(1) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		open, err := isOpenDay(ctx, st, cfg, day)
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("%s: %w", day, err))
			continue
		}
		if open {
			days = append(days, day)
		}
	}
	return days, unreadable, nil
}

func isOpenDay(ctx context.Context, st reviewStore, cfg config.Config, day civil.Date) (bool, error) {
	_, archived, err := st.ArchivedDay(ctx, day.String())
	if err != nil || archived {
		return false, err
	}
	booked, err := fullyBookedByAuto(ctx, st, cfg, day)
	if err != nil || booked {
		return false, err
	}
	return review.Pending(ctx, st, cfg, day)
}

// fullyBookedByAuto reports whether the day was booked without any
// confirmation, which only the auto mode does, no time of it is left and the
// user did not correct it since: a correction can move booked time to another
// ticket without changing the total.
func fullyBookedByAuto(ctx context.Context, st reviewStore, cfg config.Config, day civil.Date) (bool, error) {
	confirmations, err := st.Confirmations(ctx, day.String())
	if err != nil || len(confirmations) > 0 {
		return false, err
	}
	rows, err := st.LedgerRowsForDate(ctx, day.String())
	if err != nil || len(rows) == 0 {
		return false, err
	}
	records, err := st.ReviewRecords(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range records {
		if r.Day == day.String() && r.Corrections > 0 {
			return false, nil
		}
	}
	d, err := review.LoadDay(ctx, st, cfg, day)
	if err != nil {
		return false, err
	}
	booked := 0
	for _, row := range rows {
		booked += row.Minutes
	}
	return booked >= d.TotalMinutes, nil
}
