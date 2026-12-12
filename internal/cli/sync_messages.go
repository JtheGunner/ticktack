package cli

// User-facing strings of the sync report, shared with the auto digest, kept
// together so a German variant can be added later.
const (
	msgNoTimeToBook = "No time to book."

	msgConfigMissing = "no configuration found at %s: run `ticktack init` first"
	msgNoURL         = "youtrack_url is not set in the configuration: run `ticktack init` or add it to %s"
	msgNoToken       = "no YouTrack token in the keychain: run `ticktack init` to store one"
	msgCapBlocked    = "%s: the day total %s exceeds the daily cap of %s and was not acknowledged: run `ticktack review` and acknowledge it (a)"

	msgNothingConfirmed = "Nothing is confirmed for %s, so nothing was booked. Run `ticktack review` first."

	// The standard task of a project is created in YouTrack on demand.
	msgSyncCreatePrompt     = "Create standard task in: %s — continue? [y/N] "
	msgSyncTaskCreated      = "Created standard task %s in %s."
	msgSyncTaskFound        = "Using the existing standard task %s in %s."
	msgSyncTaskWouldCreate  = "Would create the standard task in: %s."
	msgSyncTaskWouldBook    = "%s: %s would be booked once the standard task exists."
	msgSyncTaskDeclined     = "Standard task not created in: %s. That time was not booked; run `ticktack sync` again to create it."
	msgSyncSinkCannotCreate = "%d item(s) skipped: the booking target cannot create standard tasks."
	// msgSyncItem is the per-item line: key, minutes, action.
	msgSyncItem         = "%-28s %4d min  %s"
	msgSyncSummaryTitle = "Summary"
	msgSyncPlanTitle    = "Plan"
	msgSyncPlan         = "Plan: %d to change, %d skipped, %d failed."
	// The totals are two box rows so they fit narrow terminals.
	msgSyncTotalsBooked  = "Created %d, updated %d, recovered %d, repaired %d, deleted %d."
	msgSyncTotalsOutcome = "Skipped %d, failed %d, not sent %d."

	// The booking lock is shared by sync, auto and undo.
	msgBookingRunActive  = "another ticktack booking run (sync, auto or undo) is active: try again when it has finished"
	msgBookingLockFailed = "cannot take the booking lock: %w"
	// msgBookingLockHelp closes the help text of the commands that take the lock.
	msgBookingLockHelp = `

Only one booking run (sync, auto or undo) is active at a time: while another
one runs, this command changes nothing and exits with code 75.`
	msgBookingLockHelpDryRun = msgBookingLockHelp + " --dry-run takes no lock."

	// msgInterrupted is the error of a run that SIGINT or SIGTERM cancelled.
	msgInterrupted = "interrupted: the step in progress was finished, the rest was not done or sent; run the command again to continue"
)

// Help texts and flag descriptions of the sync command.
const (
	msgSyncSyncShort = "Book the confirmed time of a day in YouTrack"
	msgSyncSyncLong  = `Book the items confirmed in "ticktack review" for one day in YouTrack, one
work item per ticket, day and type. Repeated runs update instead of
duplicating. Unconfirmed items are never booked; a day above the daily cap is
only booked after the cap warning was acknowledged in review.

A work item booked earlier is deleted when the day no longer has time for its
ticket, for example after the block was reassigned or discarded in review.
"ticktack undo" books it again.

With --all every day with confirmed items is booked, today included. Such a
run never deletes: a day with a booked item that would have to be removed is
left out as a whole and named, so you can run "ticktack sync --day" for it.
A day above the daily cap is named too, the other days are still booked and
the command exits with an error.` + msgBookingLockHelpDryRun
	msgSyncDayFlag    = "local day to book as YYYY-MM-DD (default: today)"
	msgSyncDryRunFlag = "print the plan without booking anything"
	msgSyncAllFlag    = "book every day with confirmed items; never deletes"

	msgSyncAllNothingConfirmed = "Nothing is confirmed yet, so nothing was booked. Run `ticktack review --all` first."
	msgSyncAllStaleDay         = "%s: not booked, because a booked work item would have to be removed: run `ticktack sync --day %s`"
	msgSyncAllDaysNotBooked    = "%d day(s) were not booked, see above"
	msgSyncAllDayWouldBook     = "%s: %s for %s would be booked once its standard task exists."
	msgSyncAllItemsFailed      = "%d item(s) failed and %d were not sent, see above"
)
