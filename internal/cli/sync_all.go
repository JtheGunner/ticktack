package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"cloud.google.com/go/civil"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/ledger"
	"github.com/JtheGunner/ticktack/internal/render"
	"github.com/JtheGunner/ticktack/internal/resolver"
	"github.com/JtheGunner/ticktack/internal/review"
	"github.com/JtheGunner/ticktack/internal/sessionizer"
	"github.com/JtheGunner/ticktack/internal/sink"
	"github.com/JtheGunner/ticktack/internal/store"
)

// runSyncAll books the confirmed items of every day that has a confirmation.
// It never deletes: a day with a stale booking is left out as a whole, because
// sending only its new items could book the same time twice. Such a day, like
// a capped or unreadable one, is reported and makes the run fail at the end.
func runSyncAll(ctx context.Context, out io.Writer, deps syncDeps, dryRun bool) error {
	// The lock comes first: nothing read below may change under another run.
	release, err := deps.lockBookingRun(dryRun)
	if err != nil {
		return err
	}
	defer release()
	cfg, cfgPath, err := deps.LoadConfig()
	if err != nil {
		return err
	}
	st, err := deps.OpenStore()
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	days, err := st.ConfirmedDays(ctx)
	if err != nil {
		return err
	}
	if len(days) == 0 {
		_, err = fmt.Fprintln(out, deps.Render.Gutter(render.StatusInfo, msgSyncAllNothingConfirmed))
		return err
	}
	var items []sessionizer.DayItem
	var blocked []error
	for _, name := range days {
		if err := ctx.Err(); err != nil {
			return err
		}
		dayItems, err := confirmedItemsToAdd(ctx, st, cfg, name)
		if err != nil {
			status := render.StatusFail
			// A dry run only announces what a real run would leave out.
			var stale staleDayError
			if dryRun && errors.As(err, &stale) {
				status = render.StatusWarn
			}
			_, _ = fmt.Fprintln(out, deps.Render.Gutter(status, SanitizeForTerminal(err.Error())))
			blocked = append(blocked, err)
			continue
		}
		items = append(items, dayItems...)
	}
	if len(items) == 0 {
		if len(blocked) == 0 {
			_, err = fmt.Fprintln(out, deps.Render.Gutter(render.StatusInfo, msgNoTimeToBook))
			return err
		}
		return fmt.Errorf(msgSyncAllDaysNotBooked, len(blocked))
	}

	target, err := deps.NewSink(cfg, cfgPath)
	if err != nil {
		return err
	}
	confirmed := items
	items, provisioned, err := provisionStandardTasks(ctx, out, deps.In, deps.Render, cfg, st, target, items, dryRun, true)
	if endsRun(ctx, err) || errors.Is(err, sink.ErrUnreachable) {
		printReport(out, deps.Render, ledger.NotSentReport(confirmed), dryRun)
		return err
	}
	if err != nil {
		return err
	}
	if dryRun {
		printWaitingDays(out, deps.Render, confirmed, provisioned.WouldCreate)
	}
	report, err := ledger.Sync(ctx, items, target, ledger.SyncOptions{
		Repo: st, DryRun: dryRun, Now: deps.Now,
		Failed:            provisioned.Failed,
		Describer:         deps.describer(cfg),
		StopOnUnreachable: true,
	})
	if len(report.Items) > 0 {
		printReport(out, deps.Render, withoutUnchanged(report), dryRun)
	}
	if err != nil {
		return err
	}
	if report.Failed > 0 || report.NotSent > 0 {
		return fmt.Errorf(msgSyncAllItemsFailed, report.Failed, report.NotSent)
	}
	if len(blocked) > 0 {
		return fmt.Errorf(msgSyncAllDaysNotBooked, len(blocked))
	}
	return nil
}

// printWaitingDays names per day the time a dry run leaves out because the
// standard task does not exist yet; the provision report only has the sums.
func printWaitingDays(out io.Writer, r render.Renderer, items []sessionizer.DayItem, missing []string) {
	for _, it := range items {
		project, ok := resolver.ParseDefaultRef(it.Ticket)
		if ok && slices.Contains(missing, project) {
			text := fmt.Sprintf(msgSyncAllDayWouldBook, it.Date, formatMinutes(it.Minutes), SanitizeForTerminal(project))
			_, _ = fmt.Fprintln(out, r.Gutter(render.StatusInfo, text))
		}
	}
}

// staleDayError is a day left out because booking it would need a deletion.
type staleDayError struct{ day civil.Date }

func (e staleDayError) Error() string { return fmt.Sprintf(msgSyncAllStaleDay, e.day, e.day) }

// confirmedItemsToAdd returns the confirmed items of the day that can be sent
// without deleting anything. An archived day has no items.
func confirmedItemsToAdd(ctx context.Context, st *store.Store, cfg config.Config, name string) ([]sessionizer.DayItem, error) {
	day, err := civil.ParseDate(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	archived, err := isArchivedDay(ctx, st, day)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", day, err)
	}
	if archived {
		return nil, nil
	}
	items, err := review.ConfirmedItems(ctx, st, cfg, day)
	var capped *review.CapBlockedError
	if errors.As(err, &capped) {
		return nil, fmt.Errorf(msgCapBlocked, capped.Day, formatMinutes(capped.TotalMinutes), formatMinutes(capped.CapMinutes))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", day, err)
	}
	d, err := review.LoadDay(ctx, st, cfg, day)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", day, err)
	}
	_, stale, err := reconciliation(ctx, st, d.Items, day)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", day, err)
	}
	if stale {
		return nil, staleDayError{day}
	}
	return items, nil
}

// withoutUnchanged drops the lines of items that are already booked as they
// are, which over many days would hide the news. The totals still count them.
func withoutUnchanged(report ledger.Report) ledger.Report {
	var news []ledger.ItemResult
	for _, it := range report.Items {
		if it.Action != ledger.ActionSkipped || it.Reason != ledger.UnchangedReason {
			news = append(news, it)
		}
	}
	report.Items = news
	return report
}
