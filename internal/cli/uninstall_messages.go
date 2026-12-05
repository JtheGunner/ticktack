package cli

// User-facing strings of `uninstall`, kept together so a German variant can
// be added later.
const (
	msgUninstallPromptIntro   = "Uninstall ticktack from this machine? This removes:"
	msgUninstallPromptAgent   = "  - the launchd agent: %s"
	msgUninstallPromptUpdater = "  - the update job: %s"
	msgUninstallPromptState   = "  - the state file: %s"
	msgUninstallPromptHook    = "  - the shell hook block in: %s"
	msgUninstallPromptToken   = "  - the YouTrack token in the OS keychain"
	msgUninstallPromptLog     = "  - the log file: %s"
	msgUninstallPromptStatus  = "  - the title probe status file: %s"
	msgUninstallPromptKept    = "The config file, the database and the ticktack binary stay; `ticktack purge` deletes the data."
	msgUninstallPromptAsk     = "Proceed? [y/N] "
	msgUninstallAborted       = "Aborted. Nothing was removed."

	msgUninstallAgentUnloaded       = "agent unloaded"
	msgUninstallAgentUnloadFailed   = "agent not unloaded: %v"
	msgUninstallUpdaterUnloaded     = "update job unloaded"
	msgUninstallUpdaterUnloadFailed = "update job not unloaded: %v"
	msgUninstallPlistRemoved        = "plist removed: %s"
	msgUninstallPlistMissing        = "no plist at %s"
	msgUninstallPlistFailed         = "plist not removed: %v"
	msgUninstallHookRemoved         = "shell hook removed from %s"
	msgUninstallHookMissing         = "no shell hook block found"
	msgUninstallHookFailed          = "shell hook not removed: %v"
	msgUninstallTokenRemoved        = "token removed from the keychain"
	msgUninstallTokenMissing        = "no token in the keychain"
	msgUninstallTokenFailed         = "token not removed: %v"
	msgUninstallLogRemoved          = "log file removed: %s"
	msgUninstallLogMissing          = "no log file at %s"
	msgUninstallLogFailed           = "log file not removed: %v"
	msgUninstallStatusRemoved       = "title status file removed: %s"
	msgUninstallStatusMissing       = "no title status file at %s"
	msgUninstallStatusFailed        = "title status file not removed: %v"
	msgUninstallStateRemoved        = "state file removed: %s"
	msgUninstallStateMissing        = "no state file at %s"
	msgUninstallStateFailed         = "state file not removed: %v"

	msgUninstallFinished = "Uninstalled. Open a new shell to drop the hook there too. " +
		"Config, database and binary are left; `ticktack purge` deletes the data."
	msgUninstallIncomplete = "Uninstall incomplete. Fix the problems above and run `ticktack uninstall` again."
)

// Help texts and flag descriptions of the uninstall command.
const (
	msgUninstallUninstallShort = "Remove the launchd jobs, shell hook, token, log and state files"
	msgUninstallUninstallLong  = "Reverses `ticktack init`: unloads and removes the update job and the launchd agent, removes the " +
		"managed block from the shell startup files, deletes the YouTrack token from the " +
		"OS keychain and deletes the log file with its backup and state files and the state files of the agent. " +
		"The config file, the database and the binary stay; `ticktack purge` deletes the data."
	msgUninstallYesFlag = "do not ask for confirmation"
)
