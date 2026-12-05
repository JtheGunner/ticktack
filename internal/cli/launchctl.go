package cli

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// The launchd operations shared by `init`, `uninstall` and `agent restart`.

// launchctlFunc runs launchctl with args and returns its combined output.
type launchctlFunc func(ctx context.Context, args ...string) (string, error)

// serviceIsLoaded asks launchd for the job named label. An answer other than
// "loaded" or "no such service" is an error: the state is then unknown.
func serviceIsLoaded(ctx context.Context, launchctl launchctlFunc, uid int, label string) (bool, error) {
	out, err := launchctl(ctx, "print", fmt.Sprintf("gui/%d/%s", uid, label))
	switch {
	case err == nil:
		return true, nil
	case isServiceNotFound(out):
		return false, nil
	default:
		return false, fmt.Errorf("launchctl print: %w: %s", err, out)
	}
}

// isServiceNotFound reports whether launchctl output says the service is not
// loaded. launchctl signals that with a non-zero exit whose code differs by
// macOS version (113, 3, 36), so the output text is matched instead:
// "Could not find service ..." or "... No such process".
func isServiceNotFound(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "could not find service") || strings.Contains(lower, "no such process")
}

// bootoutJob unloads the loaded job named label.
func bootoutJob(ctx context.Context, launchctl launchctlFunc, uid int, label string) error {
	if out, err := launchctl(ctx, "bootout", fmt.Sprintf("gui/%d/%s", uid, label)); err != nil {
		return fmt.Errorf("launchctl bootout: %w: %s", err, out)
	}
	return nil
}

// bootstrapJob loads the job defined by plist. launchd may refuse a bootstrap
// right after a bootout, so it is retried.
func bootstrapJob(ctx context.Context, launchctl launchctlFunc,
	sleep func(context.Context, time.Duration) error, uid int, plist string) error {
	domain := fmt.Sprintf("gui/%d", uid)
	for attempt := 1; ; attempt++ {
		out, err := launchctl(ctx, "bootstrap", domain, plist)
		if err == nil {
			return nil
		}
		if attempt >= bootstrapAttempts {
			return fmt.Errorf("launchctl bootstrap: %w: %s", err, out)
		}
		if err := sleep(ctx, restartPoll); err != nil {
			return err
		}
	}
}
