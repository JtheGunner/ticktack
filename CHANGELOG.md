# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- On macOS 27.3 the window-title permission lives in **System & App Protection Override**. `ticktack doctor`, the notification, the Homebrew caveat and the README name that pane (before macOS 27.3: Accessibility) and recommend **Choose Apps** with your IDEs and browser, each set to **At Any Time**.

### Fixed

- `ticktack doctor` no longer fails the window-title check while the agent could read titles within the last 24 hours: with **Choose Apps**, macOS denies every app that is not chosen, so it warns that some apps are unreadable instead.
- The agent no longer opens the settings for a denial that is normal with **Choose Apps**: it waits until titles stay unreadable for 30 minutes and does not do it at all for a binary that could read titles before.

## [0.8.0] - 2026-12-16

### Added

- `[context_max_age_by_source]` gives `git`, `shell` or `title` context its own age limit, for example `title = "6h"`. Sources without an entry use `context_max_age`, so without the table nothing changes. It decides the tier only, never the ticket. `ticktack explain` names the limit that applied.
- `ticktack review` suggests a rule for a repository whose time on at least 3 confirmed days within the last 30 days was always on the same ticket. `m <n>` creates the learned rule, `x <n>` rejects the suggestion for good. Nothing changes without your answer. `ticktack purge` also deletes the rejections.
- `[auto] autopilot_max_day` is an optional limit for the autopilot alone, for example `"12h0m0s"`. It is off unless set. A day above it is not booked, changed or deleted, also with `daily_cap_enabled = false`; the digest names it and `ticktack doctor` shows the limit. You confirm it in `ticktack review` and book it with `ticktack sync`, which do not look at this setting. Gated mode ignores it.
- Window-title hints find the repository of an IDE project by its folder name below `repo_roots`, without an entry in `[titlehint.projects]`. The name must match exactly (case-sensitive); a name that two repositories share finds none, and an explicit entry always wins. It is active as soon as `[titlehint] enabled = true` and `repo_roots` are set, after a restart of the agent. A unique match can reach tier `rule` (repo rule or standard task), so auto mode may book that time.
- Antigravity (`com.google.antigravity`) and Antigravity IDE (`com.google.antigravity-ide`) are recognised as IDEs. The default window title of Antigravity IDE puts the project first (`project — file`), so only that first part is read; file names give neither a project nor a ticket.

### Changed

- ticktack ships as an app bundle, `ticktack.app`, signed with a certificate of the project; `ticktack` in the terminal stays the same. The permission for window titles now survives upgrades. **It has to be granted once more** on this upgrade. The launchd jobs move to the program in the bundle by themselves.
- `context_max_age` decides the tier only, never the ticket. Before, a higher limit could move time between two tickets whose stretches alternate. With the default of two hours nothing changes; with another value, `"0"` included, some days now derive other tickets than before.

### Fixed

- A two-part window title of VS Code, VS Code Insiders, VSCodium, Code - OSS and Cursor without the app name (`file — project`) now yields the project instead of the file name.

## [0.7.0] - 2026-12-12

### Added

- `ticktack review --all` walks every past day that is still open, oldest first: `n` moves to the next day, `q` ends the run. Today, archived days and days the auto mode booked completely, without a correction of yours, are left out.
- `ticktack sync --all` books every day with confirmed items in one run. It creates and updates but never deletes: a day that would need a deletion is left out as a whole and named, so you can book it with `ticktack sync --day`. It stops when YouTrack does not answer. `--all` cannot be combined with `--day`.
- A logo, as SVG files in `assets/logo/` with variants for light and dark backgrounds, one colour and small sizes. The README shows it, and `social-preview.png` is the link preview image.

## [0.6.0] - 2026-12-05

### Added

- Upgrades apply themselves. `ticktack init` also installs an update job (`dev.ticktack.updater`) that runs at login, hourly and when the install location changes. After an upgrade it restarts the agent and refreshes the installed shell hook block and job definitions, always through the newly installed binary. The files are refreshed once per installed binary, also when the agent already runs it after a login. A refused refresh (settings of your own in a job definition, a broken ticktack block in a startup file) is written to the log and reported by `ticktack doctor`. `ticktack uninstall` removes the job and the state files of the agent. Coming from an earlier version, run `ticktack init` once.
- `ticktack agent restart` reloads the launchd agent when it does not run the installed binary or is not loaded, after any running booking run (`--settle` waits first).
- When macOS denies the agent reading window titles, it opens the Accessibility settings and shows a notification, once per version.
- The Homebrew formula shows a quick start after install and upgrade, and names `ticktack init` when the setup or the update job is missing.

### Changed

- `ticktack doctor` reports an agent that may still run an older binary, and has a new `update job` line that fails when the job is missing or runs another binary than the agent. The fix for denied window titles now says to switch on the entry of the new version.

### Fixed

- `ticktack init` and `ticktack uninstall` no longer cut text of your own out of a startup file whose ticktack markers are ambiguous, for example a quoted begin marker or a second begin marker before the block. They leave the file unchanged and ask you to fix the markers by hand.

## [0.5.0] - 2026-12-04

### Added

- `ticktack config update` brings an existing config in line with the options this version knows: it previews the options it would add (as commented blocks with their description) and the keys it would remove (with their old value), asks before writing (`--yes` skips the prompt, `--dry-run` writes nothing), keeps a backup as `config.toml.bak` and never touches your values or comments.
- `ticktack doctor` shows a `config options` line that warns when the config lacks options or still holds removed keys and points to `ticktack config update`.

### Changed

- The autopilot now books all presence time of a completed day. Time on `explicit` and `rule` blocks stays on its ticket; all other presence time (`learned`, `suggested` and `unknown` blocks and time without a ticket) is booked as uncertain time on the standard task of `[default_issue].project`, and mixed items are split. Without `[default_issue]` it skips such time as before. If the standard task does not exist yet and you gave no consent in `ticktack sync`, that time is skipped and the tickets already booked stay. The digest lists the origin of the uncertain time, and the `ticktack doctor` autopilot line says whether it is booked or skipped. Gated auto mode is unchanged.
- The Homebrew formula installs the shell completion for bash, zsh and fish, so `brew install JtheGunner/tap/ticktack` needs no manual `ticktack completion` step.
- The example config and the config written by `ticktack init` now list every allowed value of the `[auto]` keys (`enabled`, `mode` = `"gated"` or `"autopilot"`, `trusted_days`, `autopilot_lookback_days`) next to the key.

### Fixed

- `ticktack sync` and the autopilot no longer create a second standard task when the YouTrack search does not list the first one yet, for example when several days are booked right after one another: before creating a task they look up the stored issue directly.
- The autopilot sends the time it moves to the standard task before it reduces or removes the bookings that time came from. If sending fails, the ticket bookings stay as they were, the run reports the failure and the next run completes the day. Before, a failed send could shrink or delete those bookings until the next run.

## [0.4.0] - 2026-11-23

### Added

- Autopilot mode, an explicit opt-in form of auto mode: `[auto] enabled = true` with `mode = "autopilot"` (default `"gated"`, which behaves as before; an unknown `mode` is a config error) and optional `autopilot_lookback_days` (default `7`, 1 to 31). The agent runs it shortly after start and then every 30 minutes, with no trust gate, over the completed days of the lookback window, oldest first. It never books today, honours pauses and the booking lock, books only `explicit` and `rule` blocks, leaves any item with lower-tier time for review and never touches a day you confirmed or corrected in `ticktack review`. An error is logged once per run and retried at the next one; items already booked on a failed day stay and the next run completes the rest idempotently. `ticktack auto` does one such pass by hand and `ticktack doctor` shows an `autopilot` line. While the autopilot is on, `ticktack undo` holds every completed day of the run it reverts (migration `0011`, table `autopilot_holds`), so the undo stays undone: the autopilot skips a held day until `ticktack auto --day <day>` books it again or you confirm it in review.
- `ticktack doctor` shows a `retention` line: off or the number of days, and the number of archived days.
- New setting `retention_days` (default `0` = off; maximum `3650`; negative values are rejected). Above zero, the agent deletes once a day the raw events of days older than that many days that are fully booked (every item confirmed and in the ledger with the same minutes; any doubt keeps the events). Overrides, ledger and sync history stay. A cleaned day is archived (migration `0010`, table `archived_days`) and frozen: it cannot be re-derived, so `review`, `today`, `explain`, `sync` and `auto` refuse it with a message instead of showing an empty day, and `sync` never reconciles its bookings away. Events for an archived day that arrive later (for example from a git re-scan) are ignored; the context the following day starts from is kept. Cleaning gives up re-deriving the day, see the README section Retention.
- `ticktack purge --expired` runs the cleanup by hand after the usual confirmation (`--yes` skips it); `--dry-run` prints the number of events and days without deleting. `ticktack purge` also empties the list of archived days.
- The work item text names the commits of the booked time. `ticktack sync` and `ticktack auto` read the subjects from the repository with the local `git` when they run (unique subjects in the order they were made, at most 5 and 200 characters each, then `+N more`; merge, `fixup!` and `squash!` commits are left out; control characters are removed). Without commits, or with an unreadable repository, the text stays the short summary. The `[ticktack:<key>]` marker stays at the end. Subjects are not stored on `events`; the booked text is kept in `sync_entries` for undo, as before. Turn it off with `description_from_commits = false` (default `true`).
- Migration `0009` adds `previous_text` to `sync_entries`, the text a work item had before an update or a deletion.
- `ticktack review` offers idle gaps (holes of at least `gap_threshold` between the first and the last presence of the day) as entries. Fill one with a ticket (`t`; `s` fills the part after a split time), mark it as a break (`b`) or discard it (`d`); time in a `personal` app is never offered. A filled gap is an `explicit` block with the reason `manuell gefüllt`, created only by that action; `ticktack auto` never fills gaps, and `ticktack explain` names the manual fill.
- Breaks are stored apart from discards, are never booked, and show as their own sum in `ticktack review` and `ticktack today`.
- `z` in `ticktack review` undoes the last action of the session (repeatable) and takes it out of the review log's correction count.
- Migration `0008` adds a `kind` column (`reassign`, `discard`, `break`, `fill`) to `overrides`; existing rows become `discard` (dropped time) or `reassign`.
- Optional `[app_classes]` table that maps the bundle ID of a foreground app to `work`, `neutral` or `personal` (empty by default; an unlisted app is `work`, so nothing changes). Time in a `neutral` app (chat, video call) keeps the ticket but is only `suggested`, with the reason `foreground app class neutral`, so it is confirmed in review and not booked by `ticktack auto`. Time in a `personal` app ends the presence span and is not counted; it does not show as unassigned. `ticktack explain` names the class and the app. A manual pin is not lowered. Only the bundle ID is used; no window title is stored.
- Optional alias `tt` for `ticktack`: `ticktack init` adds it to the managed shell hook block (`alias tt=ticktack`, fish: `alias tt ticktack`) unless `tt` already exists as a command on `PATH` or as an alias or function in the rc file, or `--skip-alias` is given. Rerunning `init` upgrades an older block in place; `ticktack uninstall` removes the alias with the block. `ticktack doctor` reports the state as an informational line that is not counted as a check. The release ships no `tt` binary or symlink.
- `ticktack uninstall` reverses `ticktack init`: after one confirmation (`--yes` skips it) it unloads and removes the launchd agent, removes the managed block from the shell startup files, deletes the YouTrack token from the OS keychain and deletes the log file and the title probe status file (`title-status.json`, with any temporary file of an interrupted write). Config file, database and binary stay.
- New setting `context_max_age` (default `"2h"`; `"0"` turns the age limit for repository and branch context off, a pin from an earlier day stays `suggested`).

### Changed

- The auto-mode track record judges an archived day from its confirmations and ledger rows instead of skipping it, so a small `retention_days` cannot keep auto mode locked. The day counts only when its confirmations were timely and match the ledger rows exactly; otherwise it is skipped as before. The retention agent job reads the configuration before every run instead of only at start.
- The pause check is now fail-closed. Before, the agent and the shell hook treated a pause flag they could not read (for example a permission error, or a state directory that could not be resolved) as "not paused" and kept recording. Now an unreadable pause state counts as paused and nothing is stored until it can be read again. A missing flag file still means not paused.
- Internal: every event source (presence, window title, git scan, ActivityWatch import) implements one `Collector` interface in `internal/collector` and writes through one `Sink`; the shell hook writes through the same sink. One pause gate in front of that sink replaces the separate pause checks, and one shared loop repeats the git scan. No other behaviour changes.
- The agent's periodic git scan is now on by default: `[scan] interval` defaults to `15m` instead of off. It still runs only once `repo_paths` or `repo_roots` is set, scans at start and then at the interval, and skips scans while capture is paused. Set `interval = "0"` to turn it off; the minimum stays `5m`.
- A response from YouTrack larger than 8 MiB is now an error instead of being cut off. An unexpected status such as 400 now carries the reason YouTrack gave (shortened to one line, never the token). `Retry-After` is honoured for 503 as well as 429, and in the HTTP-date form as well as in seconds.
- `ticktack digest` no longer declares a `--last` flag. It was never read; the command always shows the most recent digest, as before.
- The content hash in the ledger now decides: `ticktack sync` skips a booked item only when its minutes and its text are unchanged, and updates it when the text changed. `ticktack undo` restores the earlier text together with the earlier minutes, and books a deleted item again with the text it had; entries of earlier versions keep the old behaviour.
- Context no longer vouches for time without limit. Time under a repository and branch that were not confirmed for longer than `context_max_age` keeps its ticket but is only tier `suggested`, with the reason `context unconfirmed for <age>`: confirm it in `ticktack review`; `ticktack auto` does not book it. A shell prompt, checkout, commit or title hint on the same repository and branch confirms the context again. This also applies to the branch a day starts with from the day before.
- A pin (`ticktack switch`) is exempt from that limit on the day it was set. On the following days it still decides the ticket, but only as `suggested`, so a forgotten pin no longer books as `explicit` for days. This does not depend on `context_max_age` and also holds with `"0"`.
- `ticktack explain` names the age of the context and its last confirmation for such a block.
- The confirmation question of `ticktack purge` names everything it deletes.

### Fixed

- A work item text that names commits no longer falls back to the short summary when a repository is only briefly unreadable: if any commit read fails (and the item is currently booked with commit subjects; a deleted, discarded or recovered item gets the fresh text), the last booked text stays until a sync reads the repository without errors. An item that never had commit subjects, and a repository that reads fine but has no matching commits, keep the summary as before. A commit that stays unreadable (for example a garbage-collected one) keeps the text from changing until it is read again.
- With more than 100 commits in one item, the text now says `+N or more` (the read is still limited to 100 commits) instead of an exact-looking `+N more`.
- `ticktack sync` no longer ignores a failed read of the booked text while deleting a stale item; the row is reported as failed and the next sync finishes the deletion, so `ticktack undo` keeps the text.
- The list of your open issues (suggestions in `ticktack review`) is now read page by page, so issues beyond the first page are no longer missing. Reading any paged YouTrack list now stops with an error after 5000 entries, and an issue summary longer than 1024 bytes is cut.
- A gap event (a hole in the presence signal) that reaches into a pause is no longer stored with the paused time: the paused part is cut off. Events without a duration are kept or dropped by their time as before. `ticktack resume` now also ends a pause whose flag file is damaged: the pause starts at the file's modification time (time before it may not be protected) and resume reports the damage. A pause log line that ends before it starts is rejected like any other damaged line. A git scan of the agent that is stopped in the middle logs the repositories it had skipped again.
- Security: every read-only `git` call of ticktack (periodic scan, `ticktack scan`, the shell hook, commit subjects) now ignores the repository's own `log.showSignature` and `core.fsmonitor` settings. A cloned repository could otherwise set `log.showSignature=true` with a `gpg.program` and make `git reflog show` run that program during a scan.
- Time inside a pause is no longer stored afterwards. `ticktack pause` and `ticktack resume` now record each pause with its start and end, and `ticktack scan`, the agent's periodic scan and `ticktack import activitywatch` drop every event that lies inside one. Before, a scan or import that ran after `ticktack resume` read the paused hours back from the git reflog or from ActivityWatch. The pause times live in `pause-intervals` in the state directory and survive `ticktack purge`. Pauses made with an earlier version are not known and are not filtered.
- Work item text no longer takes commit subjects from commits of another ticket or from a branch without a ticket: a commit is used only when it was made during the item's time and its own ticket (from its branch) equals the item's ticket, so pinned, reassigned or folded time cannot leak subjects from an unrelated or private repository.
- Reading commit subjects, and every other `git` call, no longer lazily fetches missing objects from the promisor remote of a partial clone (`GIT_NO_LAZY_FETCH=1`, plus `GIT_ALLOW_PROTOCOL=none` and `GIT_TERMINAL_PROMPT=0`, so the guard does not depend on the git version); a missing commit is skipped, keeping network calls limited to YouTrack and ActivityWatch.
- Splitting an override block in `ticktack review` without a different ticket reported success and changed nothing; it is refused with a message.
- Ending the input (or pressing Ctrl-C) at the ticket question of a split no longer carries out the split; it is cancelled.
- Concurrent writers (agent, shell hook, CLI) no longer lose events or fail with `SQLITE_BUSY`. The database now uses WAL mode and waits up to 5 s for a lock, every transaction takes the write lock when it starts, and the check for applied migrations runs inside the migration transaction. The two events of a shell prompt and every scan or import pass are stored in one transaction, so a failure stores none of them instead of a part. The `-wal` and `-shm` side files are created with mode `0600`.
- The agent and the shell hook no longer fail with `database is locked` when they open a brand-new database at the same moment. `Open` retries for up to 5 s when SQLite reports a busy database while the first open sets it up.
- The marker search on an issue's work items and the tag lookup read every page of YouTrack's answer (`$top`/`$skip`) instead of only the first. Beyond the first page the search used to report "not found" and booked duplicates. Responses are read up to 8 MiB.
- The database and the agent log file are created with mode `0600` (an existing database is narrowed to `0600`); they used to follow the umask (`0644`) inside a `0700` directory.
- `ticktack version` of a `go install` build reports the module version or `dev-<revision>` instead of `dev`.
- The generated config now documents `repo_roots` and `[default_issue]`.
- `ticktack uninstall` now deletes everything the log writer owns: the log file, its backup (`.1`), the throttle state (`.throttle`) and leftover temporary files, not only `ticktack.log`.
- `ticktack uninstall` no longer treats every `launchctl print` error as "agent not loaded". Only launchctl's "service not found" result skips the unload; any other error is reported as a failure and the command exits non-zero (the plist is still removed).
- `ticktack purge` now empties every table of the local database. The cached YouTrack project list, the remembered standard tasks and the consent to create them used to survive, so auto mode could create a standard task without asking again.

- `ticktack sync` and `ticktack auto` no longer leave time booked on a ticket the day has no time for any more. A work item booked earlier is deleted when its block was reassigned, discarded or rounded to zero; `--dry-run` lists it as `dry-run-would-delete` and `ticktack undo` books it again. A booking whose item still exists but waits for a new confirmation is left as it is.
- `ticktack sync`, `ticktack auto` and `ticktack undo` no longer run at the same time, so a scheduled `auto` and a manual `sync` cannot create the same work item twice. They share a lock file; a run that finds it taken changes nothing, says that another booking run is active and exits with code `75`. The lock is released by the operating system when a run ends, also after a crash. `--dry-run` takes no lock.

## [0.3.5] - 2026-11-17

### Added

- `ticktack review` has a help screen: type `?` (or `help`) for every action with its placeholders, a description and an example, one command per line.

### Changed

- The action overview in `ticktack review` is now a compact key bar (key and one word per action) that points to `?`. Placeholders in usage messages read `<block>`, `<ticket>`, `<time>` and `<n>` instead of `N` and `K`.

## [0.3.4] - 2026-11-17

### Changed

- `ticktack review` shows its actions as a grouped overview (Assign, Confirm, Adjust, Other) with highlighted keys instead of one long line. It shows the same overview after an unknown command, and falls back to plain text without colour support.

## [0.3.3] - 2026-11-17

### Changed

- The standard task that ticktack creates for time without a ticket now carries the `manual` tag. The tag is created when it does not exist yet; standard tasks that already exist are left untouched.

## [0.3.2] - 2026-11-17

### Added

- `daily_cap_enabled = false` turns the daily cap off: no warning in `ticktack review`, and neither `ticktack sync` nor `ticktack auto` is blocked by it.

### Changed

- `ticktack review` prints the feedback of an action below the re-rendered table, next to the prompt, so there is no need to scroll up.
- Short blocks that cannot join a same-ticket neighbour now merge with their touching neighbours of the same kind into one block that needs a ticket, instead of a long list of one- and two-minute rows.

## [0.3.1] - 2026-11-16

### Fixed

- `ticktack sync --dry-run` no longer claims "No time to book" when the time waits for a standard task that does not exist yet. It names each project and the time that would be booked once the task is created.

## [0.3.0] - 2026-11-16

### Added

- `repo_roots`: scan every repository below a folder such as `~/Projects` without listing each one.
- Standard tasks: time without a ticket is booked on a catch-all issue of the project whose name matches the repository folder, or on the global `[default_issue]`. `ticktack sync` creates a missing task after one confirmation; `ticktack auto` creates it only for projects confirmed before.
- `ticktack doctor` checks `repo_roots` and reports the age of the cached project list.

## [0.2.0] - 2026-11-16

### Added

- Styled command output: headings, aligned tables and status lines with colours and glyphs, adapted to the terminal width.
- `--no-color` flag on every command. `NO_COLOR` and `TERM=dumb` also turn colours off, and output that is not a terminal never contains ANSI codes.
- ASCII fallback for glyphs and frames when the locale is not UTF-8 or `TERM=dumb`.
- Output is measured in terminal cells, so wide characters (CJK, emoji) in paths, branches and reasons no longer break the alignment of tables, boxes and wrapped text. Measurement does not depend on the locale.
- The summary boxes of `doctor` and `sync` have a green or red border that matches their result.

### Changed

- The layout of the interactive commands' output: `init`, `doctor`, `status`, `today`, `review`, `explain`, `map`, `scan`, `sync`, `auto`, `digest`, `import`, `undo`, `purge`, `pause`, `resume` and `switch`. Scripts that parse this text must be updated; `agent`, `hook` and `version` are unchanged.
- `ticktack review` moves the tier and state of a block below its row when the terminal is too narrow for all columns, instead of cutting them.
- `ticktack digest` prints the stored digest text, which is plain ASCII without colour by design so the stored text is stable.

## [0.1.1] - 2026-11-16

### Added

- Advisory docs-drift check on pull requests: annotations for README sections whose code changed (`.github/workflows/docs-drift.yml`, `.docdrift.yaml`). It never fails the build.
- `ticktack doctor` reports a read-only database file with a fix hint.

### Changed

- Ticket keys are matched by `ticket_pattern` exactly as written, case-sensitively, in `ticktack scan`, the shell hook, review and the resolver. With the default pattern `fix/utf-8-handling` or `feat/abc-12` no longer yield a ticket. Already stored events are not rewritten.
- The shell hook honours `ticket_pattern` (it read only the default before); the pattern is loaded from the config file at each prompt, which costs microseconds.
- Context precedence is now pin, then window-title hint, then git/shell context. A hint applies only while its app is the frontmost app; the title collector records the app's bundle ID on its events for this.
- A day counts towards the auto-mode trust gate only if its review session took place on that calendar day or the next one (configured time zone). Catch-up reviews with `ticktack review --day` stay valid for booking but do not count.
- `ticktack map` help and the README now state that learned rules match the branch exactly and the repository by path prefix; there are no globs.
- `y` (confirm all) in `ticktack review` is all or nothing: if storing fails, no item is confirmed instead of only the first few.
- README "Releasing" section updated to match the release workflow.

### Fixed

- A review action and its review log entry are now stored in one transaction, so an interrupted session can no longer lose the correction record.
- Splitting unassigned time without a ticket is rejected with a clear message instead of creating a still-unassigned entry that counted as a correction.
- `ticktack doctor` judges agent freshness by the interval the installed launchd agent runs with, not the 30 s default.

## [0.1.0] - 2026-11-16

First public release.

### Added

- Passive capture: a macOS presence agent (`ticktack agent`, run by launchd), and a shell hook that reports the repository and branch at each prompt.
- Work blocks derived from presence and context, with a discrete confidence tier per block (`explicit`, `rule`, `learned`, `suggested`, `unknown`).
- Ticket attribution from branch names, configured repository rules, learned rules, manual `ticktack switch` pins and suggestions from YouTrack issues assigned to you.
- Daily commands: `status`, `today`, `switch`, `pause`, `resume`, `purge`.
- Guided setup with `ticktack init` (config, keychain token, shell hook, launchd agent) and a health check with `ticktack doctor`.
- `ticktack review` to confirm, reassign, discard, split or mark blocks as breaks; `ticktack explain` shows the signal and rule behind a block; `ticktack map` manages learned rules.
- `ticktack sync` books confirmed time idempotently, one YouTrack work item per ticket, day and type; `ticktack undo` reverts the last booking run.
- Optional integrations, all off by default: window-title hints, ActivityWatch import (`ticktack import activitywatch`, loopback only) and auto mode with a trust gate (`ticktack auto`, `ticktack digest`).
- `ticktack scan [--since YYYY-MM-DD]` reads the git reflog of the repositories in `repo_paths` (absolute or `~/` paths, one repository root per entry) and stores repo, branch, ticket hint and timestamp as context events, so work without a shell prompt such as IDE git is captured. Scanning is idempotent and honours the pause flag.
- Optional periodic scan by the agent: `[scan] interval` (off by default, minimum `5m`). `ticktack doctor` gained a "git repositories" check that reports each missing, unreadable or non-repository path.
- Example configuration in `examples/config.toml`.
- Release packaging with GoReleaser and installation through a Homebrew tap or `go install`.
- GitHub Actions: a CI workflow (lint, tests on macOS and Linux, build, `go mod tidy` check) and a tag-triggered release workflow that runs GoReleaser.

### Fixed

- The agent now waits for its window-title and scan goroutines before closing the store on shutdown.
- `ticktack today` and `ticktack init` strip terminal control characters from ticket keys, paths and external error text before printing them.
- The git scan (`ticktack scan` and the agent scan) now honours the configured `ticket_pattern` instead of always using the default.
- The ActivityWatch URL check rejects IPv4-mapped IPv6 (`[::ffff:127.0.0.1]`) and zoned loopback addresses; numerically encoded and `localhost`-lookalike hosts stay rejected.

[Unreleased]: https://github.com/JtheGunner/ticktack/compare/v0.8.0...HEAD
[0.8.0]: https://github.com/JtheGunner/ticktack/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/JtheGunner/ticktack/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/JtheGunner/ticktack/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/JtheGunner/ticktack/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/JtheGunner/ticktack/compare/v0.3.5...v0.4.0
[0.3.5]: https://github.com/JtheGunner/ticktack/compare/v0.3.4...v0.3.5
[0.3.4]: https://github.com/JtheGunner/ticktack/compare/v0.3.3...v0.3.4
[0.3.3]: https://github.com/JtheGunner/ticktack/compare/v0.3.2...v0.3.3
[0.3.2]: https://github.com/JtheGunner/ticktack/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/JtheGunner/ticktack/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/JtheGunner/ticktack/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/JtheGunner/ticktack/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/JtheGunner/ticktack/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/JtheGunner/ticktack/releases/tag/v0.1.0
