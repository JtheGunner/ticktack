package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/JtheGunner/ticktack/internal/agentstate"
	"github.com/JtheGunner/ticktack/internal/collector/title"
)

// accessibilitySettingsURL opens the privacy pane that holds the window-title
// grant: "System & App Protection Override" from macOS 27.3, "Accessibility"
// before.
const accessibilitySettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"

// titleNoticeTimeout bounds each command of the notice, which runs inside the
// title collector.
const titleNoticeTimeout = 10 * time.Second

// titleNoticeGrace is how long window titles must stay unreadable before the
// user is pointed to the permission.
const titleNoticeGrace = 30 * time.Minute

// commandRunner runs an external command and discards its output.
type commandRunner func(ctx context.Context, name string, args ...string) error

// titleNotice is a title.StatusRecorder that points the user to the missing
// permission when macOS denies reading window titles. macOS grants it per
// binary, so it does so once for each: the notice file at NoticePath holds the
// binary it was last given for.
type titleNotice struct {
	Next       title.StatusRecorder
	NoticePath string
	// Identity tells which binary is running.
	Identity func() (agentstate.Identity, error)
	Notify   func() error
	Logf     func(format string, args ...any)
	// Grace is how long the permission must stay denied before the user is
	// pointed to it. A short denial is normal when only chosen apps may be
	// read and another app is in front.
	Grace time.Duration

	// handled is the binary this process already dealt with. It keeps a failed
	// notice from being repeated on every probe.
	handled        agentstate.Identity
	identityFailed bool
	deniedSince    time.Time
}

// lastOKer is implemented by a recorder that knows when this binary last read
// a title (title.StatusFile).
type lastOKer interface{ LastOK() time.Time }

// Record implements title.StatusRecorder. It returns the error of Next; the
// notice itself is best effort and only logs.
func (n *titleNotice) Record(state title.ProbeState, at time.Time) error {
	err := n.Next.Record(state, at)
	if state != title.ProbeDenied {
		n.deniedSince = time.Time{}
		return err
	}
	if n.deniedSince.IsZero() {
		n.deniedSince = at
	}
	if at.Sub(n.deniedSince) < n.Grace || n.couldRead() {
		return err
	}
	n.pointToPermission()
	return err
}

// couldRead reports whether this binary has read a title before. Then the
// permission is granted and a denial only concerns apps that are not chosen.
func (n *titleNotice) couldRead() bool {
	r, ok := n.Next.(lastOKer)
	return ok && !r.LastOK().IsZero()
}

func (n *titleNotice) pointToPermission() {
	id, err := n.Identity()
	if err != nil {
		if !n.identityFailed {
			n.Logf("title permission notice skipped: %v", err)
		}
		n.identityFailed = true
		return
	}
	if id.Same(n.handled) {
		return
	}
	n.handled = id

	noticed, err := agentstate.Read(n.NoticePath)
	switch {
	case err == nil && noticed.Same(id):
		return
	case err != nil && !errors.Is(err, os.ErrNotExist):
		n.Logf("title permission notice record ignored: %v", err)
	}
	if err := n.Notify(); err != nil {
		n.Logf("title permission notice failed: %v", err)
		return
	}
	if err := agentstate.Write(n.NoticePath, id); err != nil {
		n.Logf("title permission notice not recorded: %v", err)
	}
}

// pointToTitlePermission returns the Notify of a titleNotice: it opens the
// settings pane and shows a notification. Only a page that cannot be
// opened is an error; a failed notification is logged, so that the page is not
// opened again for it. It does nothing outside macOS.
func pointToTitlePermission(goos string, run commandRunner, logf func(format string, args ...any)) func() error {
	return func() error {
		if goos != "darwin" {
			return nil
		}
		runBounded := func(name string, args ...string) error {
			ctx, cancel := context.WithTimeout(context.Background(), titleNoticeTimeout)
			defer cancel()
			return run(ctx, name, args...)
		}
		if err := runBounded("open", accessibilitySettingsURL); err != nil {
			return fmt.Errorf("open the privacy settings: %w", err)
		}
		script := fmt.Sprintf("display notification %q with title %q", msgAgentTitleNoticeBody, msgAgentTitleNoticeTitle)
		if err := runBounded("osascript", "-e", script); err != nil {
			logf("title permission notification not shown: %v", err)
		}
		return nil
	}
}

func runCommand(ctx context.Context, name string, args ...string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}
