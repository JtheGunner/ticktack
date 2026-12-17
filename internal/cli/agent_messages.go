package cli

// Help texts and flag descriptions of the agent command.
const (
	msgAgentAgentShort   = "Run the presence agent in the foreground"
	msgAgentIntervalFlag = "sampling interval"
)

// Notification shown when macOS denies the agent reading window titles.
const (
	msgAgentTitleNoticeTitle = "ticktack"
	msgAgentTitleNoticeBody  = "Allow your IDEs and browser under Privacy & Security > System & App Protection Override > Choose Apps (before macOS 27.3: Accessibility)."
)

// Help texts, results and errors of `agent restart`.
const (
	msgAgentRestartShort = "Reload the launchd agent after an upgrade"
	msgAgentRestartLong  = "Reloads the launchd agent when it does not run the installed binary, and loads " +
		"it when it is not loaded. It waits for a running booking run to finish first. macOS only."
	msgAgentRestartSettleFlag = "wait this long before looking, so that an upgrade in progress can finish"

	msgAgentRestartSettleNegative = "--settle must not be negative"
	msgAgentRestartNotMac         = "agent restart: the launchd agent is macOS-only; nothing to do"
	msgAgentRestartNoHome         = "cannot determine the home directory"
	msgAgentRestartNotInstalled   = "agent restart: agent not installed (no plist at %s)"
	msgAgentRestartStateBad       = "agent restart: recorded agent binary not readable: %s"
	msgAgentRestartDone           = "agent restart: agent restarted"

	msgAgentRestartPlistBad           = "read agent plist %s (run `ticktack init`): %w"
	msgAgentRestartProgramMissing     = "agent program still missing after %s; agent left alone: %w"
	msgAgentRestartLockTimeout        = "agent not restarted after waiting %s: %w"
	msgAgentRestartRefreshFailed      = "refresh installed files: %w"
	msgAgentRestartHandOff            = "handing the restart over to the installed binary %s"
	msgAgentRestartHandOffFailed      = "agent not restarted, cannot start the installed binary %s: %w"
	msgAgentRestartRunningUnknown     = "cannot tell which binary runs this restart (%s); restarting with it"
	msgAgentRestartRefreshStateBad    = "refresh record not readable, refreshing again: %s"
	msgAgentRestartRefreshNotRecorded = "refresh not recorded: %s"
	msgAgentRestartBootstrapFailed    = "agent not loaded, run `ticktack init`: %w"

	msgRefreshAmbiguousMarkers = "the markers of the managed block are not one begin line followed by " +
		"one end line; left unchanged, fix the file by hand"
	msgRefreshSharedFile = "used as the startup file of more than one shell; left unchanged, " +
		"run `ticktack init`"
	msgRefreshPlistEdited = "%s: left unchanged, because a rewrite would drop settings of your own (%s); " +
		"update it by hand, or run `ticktack init` to replace it"
)
