package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/civil"
	"github.com/spf13/cobra"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/render"
	"github.com/JtheGunner/ticktack/internal/review"
	"github.com/JtheGunner/ticktack/internal/sink"
	"github.com/JtheGunner/ticktack/internal/store"
)

// reviewStore is the store as the review command uses it.
type reviewStore interface {
	review.Store
	ArchivedDay(ctx context.Context, day string) (store.ArchivedDay, bool, error)
	ReplaceProjects(ctx context.Context, projects []store.Project, fetchedAt time.Time) error
	EarliestEventAt(ctx context.Context) (time.Time, bool, error)
	LedgerRowsForDate(ctx context.Context, date string) ([]store.LedgerRow, error)
	Close() error
}

// reviewDeps holds everything the review command touches outside pure logic.
type reviewDeps struct {
	OpenStore  func() (reviewStore, error)
	LoadConfig func() (config.Config, error)
	Now        func() time.Time
	// NewIssueSource builds the source of ticket suggestions. It is optional;
	// an error (no URL, no token) just means the review shows no suggestions.
	NewIssueSource func(cfg config.Config) (review.IssueSource, error)
	// In supplies the scripted or interactive answers, one action per line.
	In     io.Reader
	Out    io.Writer
	Render render.Renderer
}

func defaultReviewDeps(cmd *cobra.Command) reviewDeps {
	return reviewDeps{
		OpenStore: func() (reviewStore, error) {
			st, err := openLedgerStore()
			if err != nil {
				return nil, err
			}
			return st, nil
		},
		LoadConfig: func() (config.Config, error) {
			path, err := config.DefaultPath()
			if err != nil {
				return config.Config{}, err
			}
			return config.LoadOrDefault(path)
		},
		Now:            func() time.Time { return time.Now().Round(0) },
		NewIssueSource: newIssueSource,
		In:             cmd.InOrStdin(),
		Out:            cmd.OutOrStdout(),
		Render:         rendererFor(cmd, cmd.OutOrStdout()),
	}
}

func newReviewCommand() *cobra.Command {
	var day string
	var all bool
	cmd := &cobra.Command{
		Use:   "review",
		Short: msgReviewReviewShort,
		Long:  msgReviewReviewLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if all {
				return runReviewAll(cmd.Context(), defaultReviewDeps(cmd))
			}
			return runReview(cmd.Context(), defaultReviewDeps(cmd), day)
		},
	}
	cmd.Flags().StringVar(&day, "day", "", msgReviewDayFlag)
	cmd.Flags().BoolVar(&all, "all", false, msgReviewAllFlag)
	cmd.MarkFlagsMutuallyExclusive("all", "day")
	return cmd
}

// runReview drives one review session from line-based input.
func runReview(ctx context.Context, deps reviewDeps, dayFlag string) error {
	cfg, err := deps.LoadConfig()
	if err != nil {
		return err
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.Local
	}
	day, err := parseDay(dayFlag, deps.Now().In(loc))
	if err != nil {
		return err
	}
	st, err := openStoreForDay(ctx, deps.OpenStore, day)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	opts := suggestionOptions(ctx, deps, cfg, st)
	session, err := review.NewSession(ctx, st, cfg, day, deps.Now, opts...)
	if err != nil {
		return err
	}
	r := &reviewRun{ctx: ctx, s: session, out: deps.Out, render: deps.Render, in: bufio.NewScanner(deps.In), loc: loc, day: day}
	_, err = r.loop()
	return err
}

// suggestionOptions sets up the ticket suggestions of a review run and
// refreshes the cached project list with the same source.
func suggestionOptions(ctx context.Context, deps reviewDeps, cfg config.Config, st reviewStore) []review.Option {
	if deps.NewIssueSource == nil {
		return nil
	}
	// Suggestions are a convenience: any failure to set them up is ignored.
	src, err := deps.NewIssueSource(cfg)
	if err != nil || src == nil {
		return nil
	}
	refreshProjectList(ctx, deps, cfg, src, st)
	return []review.Option{review.WithIssueSource(src)}
}

// refreshProjectList refreshes the cached YouTrack project list so the review
// attributes unticketed time to the right project's standard task. It only
// runs when standard tasks are configured and the source can list projects. A
// failure never stops the review: the old cache stays in use and one line says
// so.
func refreshProjectList(ctx context.Context, deps reviewDeps, cfg config.Config, src review.IssueSource, st reviewStore) {
	if cfg.DefaultIssue == nil {
		return
	}
	provisioner, ok := src.(sink.TaskProvisioner)
	if !ok {
		return
	}
	if stale, err := review.RefreshProjects(ctx, provisioner, st, deps.Now()); stale {
		_, _ = fmt.Fprintln(deps.Out, deps.Render.Gutter(render.StatusWarn, fmt.Sprintf(msgReviewProjectsStale, SanitizeForTerminal(err.Error()))))
	}
}

type reviewRun struct {
	ctx    context.Context
	s      *review.Session
	out    io.Writer
	render render.Renderer
	in     *bufio.Scanner
	loc    *time.Location
	day    civil.Date
	// all is set for a run over every open day, which adds the "n" action.
	all bool
	// hint is printed below the key bar; an --all run names the day there.
	hint string
	// held collects the feedback lines of the running action so they print
	// below the re-rendered table, next to the prompt.
	held []string
	hold bool
}

func (r *reviewRun) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(r.out, format, args...)
}

func (r *reviewRun) println(line string) { _, _ = fmt.Fprintln(r.out, line) }

// say prints one gutter line; text must already be sanitised.
func (r *reviewRun) say(s render.Status, text string) {
	line := r.render.Gutter(s, text)
	if r.hold {
		r.held = append(r.held, line)
		return
	}
	r.println(line)
}

// flushHeld prints the held feedback lines and stops holding.
func (r *reviewRun) flushHeld() {
	r.hold = false
	for _, line := range r.held {
		r.println(line)
	}
	r.held = nil
}

// loop shows the day and runs actions until the user leaves it. next reports
// that the user asked for the following day of an --all run.
func (r *reviewRun) loop() (next bool, err error) {
	r.show()
	for {
		r.printf("%s", msgReviewPrompt)
		if !r.in.Scan() {
			r.println("")
			break
		}
		line := strings.TrimSpace(r.in.Text())
		if line == "" {
			continue
		}
		if line == "q" {
			break
		}
		if r.all && line == "n" {
			next = true
			break
		}
		r.hold = true
		refreshed, err := r.execute(strings.Fields(line))
		if err != nil {
			r.say(render.StatusFail, msgReviewError(err))
		}
		if refreshed {
			r.hold = false
			r.show()
			r.hold = true
		}
		r.flushHeld()
	}
	if err := r.in.Err(); err != nil {
		return false, err
	}
	r.finish()
	return next, r.s.Finish(r.ctx)
}

func (r *reviewRun) show() {
	entries := r.s.Entries()
	if len(entries) == 0 {
		r.say(render.StatusInfo, fmt.Sprintf(msgReviewNoEntries, r.day))
		// Still shown, so m and x never act on a suggestion nobody saw.
		r.showRuleSuggestions()
		return
	}
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, r.entryRow(e))
	}
	r.println(r.render.Heading(msgReviewHeading(r.day.String())))
	r.println("")
	for _, line := range r.render.Table([]render.Column{
		{Header: msgColBlock, Right: true},
		{Header: msgColTime},
		{Header: msgColLength, Right: true},
		{Header: msgColTicket},
		{Header: msgColTier, Stack: true},
		{Header: msgColReason, Flex: true, Wrap: true},
		{Header: msgColState, Stack: true},
	}, rows) {
		r.println(line)
	}
	r.showItems()
	if m := r.s.Day().BreakMinutes; m > 0 {
		r.say(render.StatusInfo, msgReviewBreakTotal(m))
	}
	for _, e := range entries {
		r.showSuggestions(e)
	}
	r.showLines(roundingLines(r.render, r.s.Day().Rounding, r.s.Day().Items))
	if w := r.s.CapWarning(); w != nil {
		r.say(render.StatusWarn, msgReviewCapWarning(*w))
	}
	r.showRuleSuggestions()
	r.println("")
	r.showLines(reviewKeyBarLines(r.render))
	if r.hint != "" {
		r.say(render.StatusInfo, r.hint)
	}
}

// showItems prints the rounded minutes per ticket with their tier breakdown.
func (r *reviewRun) showItems() {
	items := r.s.Day().Items
	if len(items) == 0 {
		return
	}
	rows := make([][]string, 0, len(items))
	for _, it := range items {
		rows = append(rows, []string{
			SanitizeForTerminal(ticketLabel(it.Ticket)),
			formatMinutes(it.Minutes),
			formatCertainty(it.Certainty),
		})
	}
	r.println("")
	r.println(r.render.Heading(msgTotalsHeading))
	for _, line := range r.render.Table([]render.Column{
		{Header: msgColTicket},
		{Header: msgColTime, Right: true},
		{Header: msgColCertainty, Flex: true},
	}, rows) {
		r.println(line)
	}
}

// showLines prints lines as they are. While an action runs they are held with
// the other feedback lines so they land next to the prompt.
func (r *reviewRun) showLines(lines []string) {
	for _, line := range lines {
		if r.hold {
			r.held = append(r.held, line)
			continue
		}
		r.println(line)
	}
}

// entryRow returns the table cells of one entry. The block number is the same
// 1-based index the actions accept.
func (r *reviewRun) entryRow(e review.Entry) []string {
	ticket, tier, reason := ticketLabel(e.Ticket), colorTier(r.render, e.Tier), e.Reason
	state := ""
	switch {
	case e.Kind == review.KindUnassigned:
		state = r.render.Colors.Warn(msgReviewStateNeedsTicket)
	case e.Kind == review.KindIdle:
		ticket, tier, reason = msgReviewNoTicket, "", msgReviewIdleReason
		state = r.render.Colors.Warn(msgReviewStateIdle)
	case e.Kind == review.KindBreak:
		ticket, tier, reason = msgReviewNoTicket, "", msgReviewBreakReason
		state = r.render.Colors.Dim(msgReviewStateBreak)
	case e.Confirmed:
		state = r.render.Colors.OK(msgReviewStateConfirmed)
	}
	return []string{
		strconv.Itoa(e.Index),
		e.Start.In(r.loc).Format("15:04") + "-" + e.End.In(r.loc).Format("15:04"),
		formatMinutes(e.Minutes),
		SanitizeForTerminal(ticket),
		tier,
		SanitizeForTerminal(reason),
		state,
	}
}

func (r *reviewRun) showSuggestions(e review.Entry) {
	if e.Kind != review.KindUnassigned {
		return
	}
	list, err := r.s.Suggestions(r.ctx, e.Index)
	if err != nil || len(list) == 0 {
		return
	}
	r.println("")
	r.say(render.StatusInfo, msgReviewSuggestionsHeader(e.Index))
	for i, c := range list {
		r.println(msgReviewSuggestion(i+1, c))
	}
}

// showRuleSuggestions prints the open rule suggestions. They are a
// convenience: when the history cannot be read the review goes on.
func (r *reviewRun) showRuleSuggestions() {
	list, err := r.s.RuleSuggestions(r.ctx)
	if err != nil {
		r.say(render.StatusWarn, fmt.Sprintf(msgReviewRuleSuggestionsFailed, SanitizeForTerminal(err.Error())))
		return
	}
	if len(list) == 0 {
		return
	}
	r.println("")
	r.say(render.StatusInfo, msgReviewRuleSuggestions)
	for _, s := range list {
		r.println(msgReviewRuleSuggestion(s))
	}
}

// answerRuleSuggestion accepts ("m") or rejects ("x") a rule suggestion.
func (r *reviewRun) answerRuleSuggestion(cmd string, args []string) (bool, error) {
	n := 0
	if len(args) == 1 {
		n, _ = strconv.Atoi(args[0])
	}
	if n < 1 {
		r.say(render.StatusWarn, msgReviewUsage(reviewUsage(cmd)))
		return false, nil
	}
	if cmd == "x" {
		s, err := r.s.RejectRuleSuggestion(r.ctx, n)
		if err != nil {
			return false, err
		}
		r.say(render.StatusOK, fmt.Sprintf(msgReviewRuleRejected, SanitizeForTerminal(s.Repo), SanitizeForTerminal(s.Ticket)))
		return true, nil
	}
	rule, err := r.s.AcceptRuleSuggestion(r.ctx, n)
	if err != nil {
		return false, err
	}
	r.say(render.StatusOK, msgReviewRemembered(rule))
	return true, nil
}

func (r *reviewRun) offerRemember() {
	if offer, ok := r.s.Remembering(); ok {
		r.say(render.StatusInfo, msgReviewRememberOffer(offer))
	}
}

func (r *reviewRun) remember(args []string) error {
	wholeRepo := false
	switch {
	case len(args) == 1 && args[0] == "repo":
		wholeRepo = true
	case len(args) > 0:
		r.say(render.StatusWarn, msgReviewUsage(reviewUsage("r")))
		return nil
	}
	rule, err := r.s.Remember(r.ctx, wholeRepo)
	if err != nil {
		return err
	}
	r.say(render.StatusOK, msgReviewRemembered(rule))
	return nil
}

func (r *reviewRun) finish() {
	sum := r.s.Summary()
	r.println("")
	r.say(render.StatusInfo, msgReviewSummary(sum))
	if sum.CapBlocked {
		r.say(render.StatusWarn, msgReviewCapBlocked)
	}
	// An --all run names the next step once, after its last day.
	if r.all {
		return
	}
	if sum.Confirmed == 0 {
		r.say(render.StatusInfo, msgReviewNothingYet)
		return
	}
	r.say(render.StatusGo, msgReviewNextStep)
}

// execute runs one action. refreshed reports whether the entry list changed
// and must be printed again.
func (r *reviewRun) execute(f []string) (refreshed bool, err error) {
	cmd, args := f[0], f[1:]
	switch cmd {
	case "?", "help":
		r.showLines(reviewHelpLines(r.render))
		return false, nil
	case "a":
		if err := r.s.AcknowledgeCap(r.ctx); err != nil {
			return false, err
		}
		r.say(render.StatusOK, msgReviewCapAcked)
		return true, nil
	case "y":
		n, err := r.s.ConfirmAll(r.ctx)
		if err != nil {
			return false, err
		}
		r.say(render.StatusOK, fmt.Sprintf(msgReviewConfirmAll, n))
		return true, nil
	case "r":
		err := r.remember(args)
		return err == nil, err
	case "m", "x":
		return r.answerRuleSuggestion(cmd, args)
	case "z":
		if len(args) > 0 {
			r.say(render.StatusWarn, msgReviewUsage(reviewUsage("z")))
			return false, nil
		}
		err := r.undo()
		return err == nil, err
	case "c", "d", "b", "t", "s", "u":
		return r.entryAction(cmd, args)
	}
	r.say(render.StatusWarn, msgReviewUnknownCommand(strings.Join(f, " ")))
	r.showLines(reviewKeyBarLines(r.render))
	return false, nil
}

func (r *reviewRun) entryAction(cmd string, args []string) (bool, error) {
	usage := reviewUsage(cmd)
	min, max := 1, 1
	switch cmd {
	case "t", "u":
		min, max = 2, 2
	case "s":
		min, max = 2, 3
	}
	if len(args) < min || len(args) > max {
		r.say(render.StatusWarn, msgReviewUsage(usage))
		return false, nil
	}
	n, err := strconv.Atoi(args[0])
	if err != nil {
		r.say(render.StatusWarn, msgReviewUsage(usage))
		return false, nil
	}
	switch cmd {
	case "c":
		err = r.confirm(n)
	case "d":
		if err = r.s.Discard(r.ctx, n); err == nil {
			r.say(render.StatusOK, fmt.Sprintf(msgReviewDiscarded, n))
		}
	case "b":
		if err = r.s.MarkBreak(r.ctx, n); err == nil {
			r.say(render.StatusOK, fmt.Sprintf(msgReviewBreak, n))
		}
	case "t":
		if err = r.s.Reassign(r.ctx, n, args[1]); err == nil {
			r.say(render.StatusOK, fmt.Sprintf(msgReviewReassigned, n, SanitizeForTerminal(strings.ToUpper(args[1]))))
			r.offerRemember()
		}
	case "u":
		err = r.useSuggestion(n, args[1])
	case "s":
		err = r.split(n, args[1:])
		if errors.Is(err, errSplitCancelled) {
			r.say(render.StatusWarn, msgReviewSplitCancelled)
			return false, nil
		}
	}
	return err == nil, err
}

// undo takes back the last override this session created and reports what was
// removed and what the review log now counts. With nothing to undo it says so
// and changes nothing.
func (r *reviewRun) undo() error {
	o, err := r.s.UndoLast(r.ctx)
	if errors.Is(err, review.ErrNothingToUndo) {
		r.say(render.StatusInfo, msgReviewNothingToUndo)
		return nil
	}
	if err != nil {
		return err
	}
	r.say(render.StatusOK, msgReviewUndone(
		o.EffectiveKind(), SanitizeForTerminal(o.Ticket),
		o.Start.In(r.loc).Format("15:04"), o.End.In(r.loc).Format("15:04"), r.s.Corrections()))
	return nil
}

func (r *reviewRun) useSuggestion(n int, rawK string) error {
	k, err := strconv.Atoi(rawK)
	if err != nil {
		r.say(render.StatusWarn, msgReviewUsage(reviewUsage("u")))
		return nil
	}
	ticket, err := r.s.ReassignSuggestion(r.ctx, n, k)
	if err != nil {
		return err
	}
	r.say(render.StatusOK, fmt.Sprintf(msgReviewReassigned, n, SanitizeForTerminal(ticket)))
	r.say(render.StatusInfo, msgReviewSuggestionNeedsConfirm)
	r.offerRemember()
	return nil
}

func (r *reviewRun) confirm(n int) error {
	if err := r.s.Confirm(r.ctx, n); err != nil {
		return err
	}
	r.say(render.StatusOK, fmt.Sprintf(msgReviewConfirmed, SanitizeForTerminal(r.s.Entries()[n-1].Ticket)))
	return nil
}

// errSplitCancelled reports a split abandoned because the ticket question got
// no answer.
var errSplitCancelled = errors.New("split cancelled")

func (r *reviewRun) split(n int, rest []string) error {
	// Validate the time before asking for the ticket.
	if _, err := r.s.SplitAt(n, rest[0]); err != nil {
		return err
	}
	ticket := ""
	if len(rest) > 1 {
		ticket = rest[1]
	} else {
		current := r.s.Entries()[n-1].Ticket
		if current == "" {
			current = msgUnassigned
		}
		r.printf(msgReviewSplitPrompt, SanitizeForTerminal(current))
		// No answer (end of input, or a read cancelled by the context) is not
		// consent: the split is abandoned. The loop's next read reports the
		// end of input or the cancellation.
		if !r.in.Scan() {
			r.println("")
			return errSplitCancelled
		}
		ticket = strings.TrimSpace(r.in.Text())
	}
	if err := r.s.Split(r.ctx, n, rest[0], ticket); err != nil {
		return err
	}
	r.say(render.StatusOK, fmt.Sprintf(msgReviewSplit, n, SanitizeForTerminal(rest[0])))
	return nil
}
