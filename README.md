<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/lockup-dark.svg">
    <img src="assets/logo/lockup-light.svg" alt="ticktack" width="360">
  </picture>
</h1>

**Passive time tracking that ends in reviewed YouTrack work items.**
It watches when you are at the keyboard and which repository and branch you work on, then proposes the time sheet. You review it before anything is booked.

<code>🖥️ presence + 🌿 shell context (repo, branch)</code> &nbsp;→&nbsp; <code>🧮 work blocks</code> &nbsp;→&nbsp; <code>✅ review</code> &nbsp;→&nbsp; <code>📒 YouTrack</code>

![License](https://img.shields.io/badge/license-MIT-22c55e?style=flat-square)
![Go](https://img.shields.io/badge/go-1.27.3%2B-3776ab?style=flat-square&logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/platform-macOS-0ea5e9?style=flat-square&logo=apple&logoColor=white)
![Privacy](https://img.shields.io/badge/telemetry-none-8b5cf6?style=flat-square)
[![Release](https://img.shields.io/github/v/release/JtheGunner/ticktack?style=flat-square&color=22c55e&label=release)](https://github.com/JtheGunner/ticktack/releases)

</div>

---

## 🎯 What it is

`ticktack` is a single-binary command line tool for people who book their time in [YouTrack](https://www.jetbrains.com/youtrack/) and forget to do it. It records small, privacy-preserving signals in the background and turns them into a daily proposal: "2h15 on ABC-12, 45m on ABC-31".

You stay in control. Every block is shown with the reason it was attributed to a ticket, you correct what is wrong, and only then does `ticktack sync` write the work items.

|    | Idea                    | What it means                                                                                  |
|:--:|-------------------------|------------------------------------------------------------------------------------------------|
| 🫥 | **Passive**             | No timers to start or stop. A launchd agent samples presence; a shell hook reports repo and branch; `ticktack scan` fills gaps from the git reflog. |
| 🔒 | **Private by design**   | No window titles, screenshots, keystrokes or file contents are stored. No telemetry.           |
| 🔍 | **Explainable**         | `ticktack explain` shows the signal and rule behind every block.                               |
| ♻️ | **Idempotent booking**  | One work item per ticket, day and type. Syncing twice updates instead of duplicating.          |
| ↩️ | **Reversible**          | `ticktack undo` reverts the last booking run.                                                  |

---

## 🧭 How it works

Two independent signals are combined. **Presence** says whether you were at the machine. **Context** says what you were working on (repository, branch, manual pin). Time to book is the intersection of both; context alone never produces a duration.

```text
  presence agent ──┐                                   ┌── overrides (your corrections)
  shell hook     ──┤
  git reflog scan──┼─▶ events (append-only) ─▶ blocks ─┤
  manual pins    ──┘     presence ∩ context            └── rules ─▶ review ─▶ sync ─▶ YouTrack
                                                                              │
                                                                          ledger (idempotent)
```

Blocks are always re-derived from the stored events, your rules and your overrides. Corrections never rewrite events.

When several context signals disagree, the strongest one wins:

1. **Pin** — `ticktack switch <TICKET>` holds until you clear it (`--clear` or `switch auto`).
2. **Window-title hint** — the optional title collector's ticket or project, but only while the hinted app is the frontmost app. While another app is in front, or after you leave it, the hint is ignored.
3. **Git and shell context** — the branch, repository rules and learned rules.

A ticket key in a branch name is matched by `ticket_pattern` exactly as written, so the default `[A-Z][A-Z0-9]+-\d+` reads `feat/ABC-12-x` as `ABC-12` but `fix/utf-8-handling` or `feat/abc-12` as no ticket. Scan, the shell hook, review and `switch` all use that one pattern. Tickets you type (`ticktack switch`, reassigning in review) are upper-cased before they are checked against the pattern, so a custom pattern with lower-case letters cannot be entered that way.

Each block carries a discrete confidence tier:

| Tier        | Meaning                                                                  |
|-------------|--------------------------------------------------------------------------|
| `explicit`  | The ticket is named outright: pinned with `ticktack switch`, or found in the branch name. |
| `rule`      | A repository rule from your config (`[[rules]]`).                        |
| `learned`   | A rule taught during review or managed with `ticktack map`.              |
| `suggested` | A proposal that needs your confirmation: context that was not confirmed for longer than `context_max_age`, or one of your assigned, in-progress YouTrack issues. |
| `unknown`   | No attribution. Never booked until you assign it.                        |

Context loses certainty with age. A branch seen at 08:00 does not vouch for the whole day: once it has gone unconfirmed for `context_max_age` (default two hours), the time keeps its ticket but drops to `suggested` with the reason `context unconfirmed for <age>`, so you check it in review and auto mode does not book it. Any context event on the same repository and branch confirms it again: a shell prompt, a checkout, a commit, a title hint. A pin is exempt on the day you set it; on the following days it still applies, but only as `suggested`. That holds whatever `context_max_age` is: `"0"` turns off the age limit for repository and branch context, not the day rule of a pin. `ticktack explain` names the age and the last confirmation.

The limit decides how sure a time is, never which ticket it gets. Short stretches are folded into or merged with their neighbours as under the default of two hours, whatever `context_max_age` is set to; the configured value then gives each stretch its tier.

Sources can have their own limit. A window title seen once says less about the hours that follow in a browser than in an editor, so you may want to trust it longer or shorter than a shell prompt:

```toml
[context_max_age_by_source]
title = "6h"
shell = "1h"
```

The keys are `git`, `shell` and `title`; a source without an entry uses `context_max_age`, and `"0"` turns the limit off for that source. When several sources confirmed the same repository and branch, the context stays confirmed until the latest of their limits ends, so a later confirmation never shortens it. One exception: a window title hint applies only while its app is in front, so the time it vouched for does not carry past midnight. The next day starts from the other sources' confirmations until a new title is seen.

---

## 📦 Install

**Homebrew** (macOS):

```sh
brew install JtheGunner/tap/ticktack
```

**Go** (1.27.3 or newer):

```sh
go install github.com/JtheGunner/ticktack/cmd/ticktack@latest
```

Check the install with `ticktack version`. A `go install` build reports the module version, or `dev-<revision>` when built from a checkout.

A Homebrew install is an app bundle, `ticktack.app`, signed with the certificate of the project, and `ticktack` in your terminal is a link to the program inside it. A `go install` build is a bare binary.

Homebrew prints a short quick start after every install and upgrade. It tells you when the launchd agent or the update job is not installed yet.

`ticktack init` installs two launchd jobs: the presence agent (`dev.ticktack.agent`) and the update job (`dev.ticktack.updater`), which restarts the agent after an upgrade (see [Upgrading](#-upgrading)). It writes two things into their definitions:

- **The path of the binary, in a form that survives upgrades.** A Homebrew install is referenced through its `opt` link to the program in the bundle (`<prefix>/opt/ticktack/ticktack.app/Contents/MacOS/ticktack`), not the versioned Cellar directory. Any other install is referenced through the path it was started from, without following symlinks.
- **The directories in use at that moment** (`XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`, or their defaults, and for the update job also an absolute `ZDOTDIR`). launchd does not inherit your shell environment, so this keeps the jobs on the same config file, database, pause flag and shell startup file as the CLI.

Rerun `ticktack init` (it is safe to repeat) after moving the binary or changing one of those variables.

`ticktack doctor` checks both jobs:

- **`launchd agent`:** the program named in the agent definition exists, is the binary you are running and is the one the running agent was started from, and the agent stored a presence sample recently. For a stale agent it says to wait a minute for the update job or to run `ticktack agent restart`.
- **`update job`:** its definition is installed and runs the same binary as the agent. The line is skipped without an agent. `doctor` does not ask launchd whether the update job is loaded.

`ticktack doctor` does not compare the directories in the job definitions with your current environment.

> [!NOTE]
> The capture agents (presence sampling, launchd) are macOS-only and rely on the system tools `ioreg` and `lsappinfo`. The review and sync commands are plain Go.

### Shell completion

A Homebrew install sets up completion for `bash`, `zsh` and `fish` by itself. Open a new shell after installing; zsh also needs `autoload -Uz compinit && compinit` in `~/.zshrc` if completion is not active yet.

For any other install (for example `go install`), `ticktack completion SHELL` prints a completion script for `bash`, `zsh`, `fish` or `powershell`. With zsh:

```sh
mkdir -p ~/.zfunc
ticktack completion zsh > ~/.zfunc/_ticktack
```

Then add `fpath=(~/.zfunc $fpath)` to `~/.zshrc` before `compinit` and open a new shell. Run `ticktack completion SHELL --help` for the other shells.

### Uninstall

`ticktack uninstall` reverses `ticktack init`. It lists what it is about to remove, asks once (`--yes` skips the question) and then:

| | Removed | Where |
|:--|:--|:--|
| 🔁 | Update job, unloaded first | `~/Library/LaunchAgents/dev.ticktack.updater.plist` |
| 🖥️ | launchd agent, unloaded first | `~/Library/LaunchAgents/dev.ticktack.agent.plist` |
| 🐚 | Managed shell hook block; the rest of the file stays | `$ZDOTDIR/.zshrc` or `~/.zshrc`, `~/.bashrc`, `~/.bash_profile`, `~/.bash_login`, `~/.profile`, `~/.config/fish/config.fish` |
| 🔑 | YouTrack token | OS keychain |
| 📜 | Log file with its backup (`.1`), throttle state (`.throttle`) and temporary files | `~/.local/state/ticktack/ticktack.log` (or under `XDG_STATE_HOME`) |
| 🔎 | Title probe status file (`title-status.json`) and temporary files of an interrupted write | `~/.local/state/ticktack/` (or under `XDG_STATE_HOME`) |
| 🗒️ | State files of the agent (`agent-state.json`, `refresh-state.json`, `title-notice.json`) | `~/.local/state/ticktack/` (or under `XDG_STATE_HOME`) |

The config file, the database and the binary stay. A step that fails is reported, the other steps still run, and the command exits non-zero; running it again is safe. If launchd cannot tell whether a job is loaded, that counts as a failure too (its plist is still removed, so the job does not start at the next login). Shells that are already open keep the hook until you restart them.

To leave nothing behind:

```sh
ticktack uninstall   # launchd jobs, shell hook, token, log, state files
ticktack purge       # every row of the local database
```

Then remove the binary (`brew uninstall ticktack`, or delete it from your Go bin directory) and, if you like, the directories `~/.config/ticktack`, `~/.local/share/ticktack` and `~/.local/state/ticktack`. Nothing in YouTrack is touched: work items that were booked stay booked.

---

## 🆙 Upgrading

```sh
brew upgrade ticktack
ticktack doctor        # verify; every problem names its fix
```

The update job waits 30 seconds before it restarts the agent, so run `ticktack doctor` after about a minute; on the first upgrade from 0.5.0 or older, run it after `ticktack init`.

> [!IMPORTANT]
> Coming from 0.5.0 or older, there is no update job yet. Run `ticktack init` once after that upgrade. Later upgrades then apply themselves.

### What applies itself

The update job runs at login, once an hour and when the install location changes. It runs `ticktack agent restart --settle 30s`, so an upgrade has 30 seconds to finish first. This works for a Homebrew install and for a binary you replace in place. When the job was started from the old version, it hands the restart over to the installed binary, so the new version does the steps below.

| | At an upgrade |
|:--|:--|
| 🔗 | **Linking and shell completion:** Homebrew links the binary and generates the completion files itself. |
| 🐚 | **Shell hook:** refreshed by the update job. |
| ▶️ | **launchd agent:** restarted by the update job. |
| 🔐 | **macOS permissions:** the keychain token stays, and a Homebrew install keeps the permission for window titles (below). |
| 🧾 | **Config:** never changed. |
| 🗄️ | **Database:** schema changes apply by themselves when ticktack opens it. Nothing to do. |

The files are refreshed once for every installed binary, also when the agent already runs it, for example after a login. When the agent does not run the installed binary, the restart:

| | Step |
|:--|:--|
| ⏳ | Waits for a running booking run, then stops the agent. After ten minutes it gives up and leaves the agent running; the update job tries again on its next run. |
| 🐚 | Rewrites the managed shell hook block in your startup files. The `tt` alias stays or stays out, as it was. |
| 🧾 | Rewrites the definitions of the agent and of the update job. A changed update job definition takes effect at the next login. |
| ▶️ | Starts the new agent. |

Only what is already installed is rewritten. Your config file is never touched (`ticktack config update` is described under Configuration). Shells that are already open keep the old hook until you restart them. The restart also loads an agent that is not loaded; to stop capture, use `ticktack pause`.

A rewritten definition takes the values of the new version: a changed value of a setting ticktack writes itself, such as `StartInterval` or `KeepAlive`, is overwritten.

A refresh can be refused. The agent still starts. The refusal is written to the log (`ticktack.log`), `ticktack doctor` reports it, and it is not retried before the next upgrade. The `doctor` warning stays until `ticktack init` or the next upgrade refreshes the files again, even after a fix by hand:

| Refused because | Fix |
|---|---|
| A job definition holds settings of your own that a rewrite would drop. | `ticktack init` replaces the definition without them. To keep them, update the file by hand; the `doctor` warning then stays, and comes back after later upgrades. |
| The ticktack block in a startup file is broken: it needs exactly one begin and one end marker, in this order, each on its own line. | Repair the markers by hand, then run `ticktack init`. |
| One startup file serves more than one shell, for example through a symlink. | Give each shell its own startup file, then run `ticktack init`. While the file stays shared, `ticktack init` writes the hook of the shell you run it for, and the warning comes back shortly after each `ticktack init` and after every upgrade. |

### What you have to do

For a Homebrew install, nothing: macOS ties the permission for window titles to the app bundle and its certificate, so it survives upgrades.

It has to be granted anew once, on the first upgrade to the app bundle (from 0.7.0 or older). A `go install` build needs it after every upgrade. When macOS denies the agent reading titles, and still cannot after 30 minutes, the agent opens the privacy settings and shows a notification, once per version.

1. Open **System Settings → Privacy & Security → System & App Protection Override** (before macOS 27.3: **Accessibility**, where you switch on the ticktack entry and skip to step 3).
2. Choose **Choose Apps**, add the apps whose titles ticktack should read (your IDEs and browser) and set each to **At Any Time**. ticktack reads only the frontmost app, so apps you leave out give no title hint; `ticktack doctor` then warns "some apps" instead of failing. **Override System Protections** also works, but gives ticktack access to all data and the whole Mac.
3. Under **Automation**, check that System Events is still allowed (before macOS 27.3).
4. Remove the entries of earlier versions if you like.

> [!IMPORTANT]
> After going back to a release without the app bundle (0.7.0 or older), run `ticktack init`: the launchd jobs still name the program inside the bundle.

> [!NOTE]
> macOS may list the update job as `sh` under **Login Items**, because the job starts ticktack through `/bin/sh`.

If `brew upgrade` cannot link ticktack because of a completion file you wrote by hand, run `brew link --overwrite ticktack` once.

---

## ⌨️ The `tt` alias

The binary is called `ticktack`. `tt` is an optional shell alias for it, not a second binary: the release archive and the Homebrew formula install no `tt` file, so they cannot collide with another package or with a tool of yours.

`ticktack init` adds `alias tt=ticktack` (fish: `alias tt ticktack`) to the same managed block as the shell hook. Skip it with `--skip-alias`. Running `init` again keeps the block in sync: an older block without the alias gains it, `--skip-alias` takes it out, and the file never changes when nothing else did.

`init` does not set the alias when `tt` already exists, and says so. It looks for:

- a command named `tt` on your `PATH`;
- an `alias tt` or a function `tt` in the shell startup file `init` edits, outside the managed block.

An alias or function defined anywhere else cannot be seen, because `init` reads that one file and never runs your shell: a plugin, a file your rc sources, or something set only in the current session. If that applies, your own definition and the managed one both exist and the one loaded last wins; remove the alias line from the block or run `init --skip-alias`.

`ticktack doctor` lists the state as an informational line (`alias tt`): set, not set, or skipped because `tt` already exists. It is never counted as a check and never changes the exit status. `ticktack uninstall` removes the alias with the rest of the block.

---

## 🚀 Quick start

```sh
# 1. Guided setup: config file, YouTrack token (keychain), shell hook, launchd jobs
ticktack init --url https://your-company.youtrack.cloud

# 2. Verify everything; every problem names its fix
ticktack doctor

# 3. Work as usual. Look at what ticktack sees at any time
ticktack status
ticktack today

# 4. End of day: confirm, reassign, split or discard blocks
ticktack review

# 5. Book the confirmed items in YouTrack
ticktack sync

# Changed your mind?
ticktack undo
```

Left some days open? Both commands take `--all` instead of a day:

```sh
ticktack review --all   # every past day that is still open, oldest first
ticktack sync --all     # every day with confirmed items
```

- `review --all` leaves out today, archived days and days whose whole time the auto mode already booked. A day where it left time unbooked is shown. Type `n` for the next day and `q` to end the run; what you confirmed stays.
- `sync --all` includes today and never deletes. A day with a booked work item that would have to be removed is left out as a whole and named, so you can run `ticktack sync --day` for it. A day above the daily cap is named too; the other days are still booked and the command exits with an error.

`ticktack sync` keeps YouTrack in step with the day. The commit subjects in a work item come only from commits whose own branch carries the item's ticket; time moved to a ticket by a pin or a reassignment does not pull in commits from other branches or repositories. A work item booked earlier is deleted when its block was later reassigned, discarded or rounded to zero; `--dry-run` shows the deletion first and `ticktack undo` books the item again with the text it had. A booked item is left alone only when both its minutes and its text are unchanged; a new commit that changes the text updates the item, and `ticktack undo` restores the earlier minutes together with the earlier text. A booking whose item still exists but waits for a new confirmation is left untouched. A booked work item that was deleted in YouTrack is booked again by the next sync and reported as `repaired`.

> [!NOTE]
> Only one booking run is active at a time. `ticktack sync`, `ticktack auto` and `ticktack undo` share a lock file (`booking.lock` next to the database), so a scheduled `auto` and a manual `sync` cannot book the same work item twice. A run that finds the lock taken does not wait: it changes nothing, prints `another ticktack booking run (sync, auto or undo) is active` and exits with code `75`. Run it again once the other one has finished. The operating system releases the lock when a run ends, also after an abort or a crash, so there is never a stale lock to remove. `--dry-run` takes no lock.

> [!NOTE]
> Ctrl-C (SIGINT) or SIGTERM stops `sync`, `auto` and `undo` in an orderly way: the work item currently being sent is finished, including its ledger entry, and no further item is started. The items not started are reported as `not-sent`, and the command exits with code `130`; running it again continues. If a real failure happened as well (for example a rejected token during `undo`), it is printed next to the interruption notice and the exit code is `1`, so `130` always means a clean interruption; `75` still takes precedence. A second signal while it finishes ends the process at once. `ticktack init` also stops on the first signal, including at the hidden token prompt, and exits with `130` without storing anything that was being typed. Work on one item is bounded to two minutes, whether or not a signal arrived.

`ticktack init` explains each of its four steps and lets you skip any of them; rerunning it is safe. Create the token in your YouTrack profile as a permanent token. It is read with hidden input and stored in the OS keychain.

Inside `ticktack review` the prompt accepts:

| | Action | Effect |
|:--|:--|:--|
| ✅ | `c N` | Confirm block N. Idle gaps and breaks cannot be confirmed. |
| ✅ | `y` | Confirm all blocks (all or nothing: if storing fails, none of them is confirmed). |
| 🎫 | `t N TICKET` | Assign block N to a ticket. On an idle gap this fills the gap. |
| 💡 | `u N K` | Take suggestion K for block N. |
| 🧠 | `r` | Remember the last reassignment as a rule. |
| 🔁 | `m N` | Create the rule of rule suggestion N. |
| 🚫 | `x N` | Reject rule suggestion N for good. |
| ✂️ | `s N HH:MM [TICKET]` | Split block N. Without a ticket the second part keeps the ticket; on an override block (reassigned or filled) that does nothing, so it is refused. Without an answer to the ticket question (end of input, Ctrl-C) nothing is split. |
| ☕ | `b N` | Mark block N or an idle gap as a break: not booked, shown as its own sum. |
| 🗑️ | `d N` | Discard block N, or dismiss an idle gap. |
| ↩️ | `z` | Undo the last action of this session. Repeat to go further back. |
| ⚠️ | `a` | Acknowledge the daily cap. |
| 🚪 | `q` | Quit. |

**Rule suggestions.** When your confirmed days show that a repository always belongs to the same ticket, `review` (also with `--all`) lists a numbered suggestion below the day. `m N` turns it into a learned rule for the whole repository, `x N` rejects it. An unanswered suggestion stays open; `y` does not accept it, and `ticktack auto` never does.

- **Consistent history.** Within the last 30 calendar days, today included, at least 3 confirmed days have time in the repository and all of that time is on the same ticket. Both numbers are fixed. Unconfirmed, discarded and paused time counts neither way, and archived days are skipped.
- **Time that counts.** Only time a learned rule would change: no ticket in the branch, no rule, no manual switch. Time that stayed on a [standard task](#️-standard-tasks) yields no suggestion for that task, and it speaks against any other ticket.
- **No suggestion** when a `[[rules]]` entry or a learned rule, also one for a single branch, already covers the repository.
- **Accepting** writes the same kind of rule as `r`: `ticktack map` lists and removes it, it is not a correction for the trust gate of auto mode, and it applies to past days too. Overrides stay as they are; an item whose minutes change needs a new confirmation. `z` does not take it back.
- **Rejecting** holds for that repository and ticket. Another ticket may be suggested for the repository later. There is no command to take a rejection back; `ticktack purge` empties the list together with all other data.

**Idle gaps.** A hole of at least `gap_threshold` between two stretches of presence on the same day (a meeting without keyboard, say) shows up as an `idle gap` entry. Time before the first and after the last presence of the day is never offered, and neither is time in a `personal` app (see `[app_classes]`): it is not counted and a fill never covers it. You can fill the gap with a ticket (`t`; `s` fills only the part after the split time), mark it as a break (`b`) or discard it (`d`). A filled gap becomes an `explicit` block with the reason `manuell gefüllt`; it is the only way time without presence enters a day, and only through your action in review, so no duration is derived from context and `ticktack auto` never fills a gap. A gap that was filled, marked or discarded is not offered again. `ticktack explain` names a manual fill.

**Breaks.** A break is stored separately from a discard, is never booked and is shown as its own sum (`Breaks: …`) in `review` and `today`, apart from the booked totals.

**Undo.** `z` removes the override your session created last, together with what it added to the review log; with nothing left to undo it says so and changes nothing. Overrides of earlier sessions are not touched, and a learned rule written with `r` stays (remove it with `ticktack map rm`).

---

## ⚙️ Configuration

The config file is optional; every key has a default.

| Location       | Path                                                              |
|----------------|-------------------------------------------------------------------|
| 📄 Config      | `$XDG_CONFIG_HOME/ticktack/config.toml` (default `~/.config/ticktack/config.toml`) |
| 🗄️ Database    | `$XDG_DATA_HOME/ticktack/events.db` (default `~/.local/share/ticktack/events.db`)  |
| 📝 Log + pause state | `$XDG_STATE_HOME/ticktack/` (default `~/.local/state/ticktack/`)  |

The log file `ticktack.log` stays bounded: above 1 MiB it is rotated into a single `ticktack.log.1`, and an identical message is written at most once every 10 minutes.

A complete, commented example lives in [`examples/config.toml`](examples/config.toml). Unknown keys are rejected so typos do not go unnoticed.

**After an upgrade.** A new version can add options and drop old ones, and your existing config is never rewritten on its own. `ticktack doctor` shows a `config options` line that tells you when the file is behind and points to `ticktack config update`. The command previews what it would change: the options it would add (as commented blocks with their description) and the keys it would remove (with their old value). It asks before writing, keeps a backup as `config.toml.bak` next to the file (mode `0600`, overwritten on each run) and follows a symlinked config, so the backup sits next to the real file. Your values and comments are never touched. Two limits: a top-level key placed below a table header is read as a key of that table and would be removed, and a commented-out leftover of a removed option is not detected and stays.

| Key                  | Default                | Meaning                                                          |
|----------------------|------------------------|------------------------------------------------------------------|
| `youtrack_url`       | none                   | Base URL of your YouTrack instance. Must use `https`; plain `http` is accepted only for `localhost`, `127.0.0.0/8` and `::1`. |
| `gap_threshold`      | `"5m0s"`               | Presence gaps longer than this end a work block.                 |
| `idle_threshold`     | `"3m0s"`               | A presence sample with at least this much idle time is ignored; time after the last input is never booked. |
| `min_block_duration` | `"10m0s"`              | Shorter blocks join a same-ticket neighbour, fold into the ticket they sit between (only when the short block itself is `explicit` or `rule`; the result never has a higher tier than either side), or become one block that needs a ticket. |
| `context_max_age`    | `"2h0m0s"`             | Context not confirmed for this long is only `suggested`. It changes the tier only, never the ticket. `"0"` turns this limit off. A pin does not depend on it: it is `suggested` from the day after it was set, also with `"0"`. |
| `[context_max_age_by_source]` | empty | The same limit for one source (`git`, `shell`, `title`) in place of `context_max_age`. |
| `rounding`           | `"15m0s"`              | Booked durations are rounded to a multiple of this. Must be whole minutes; `"1m"` books exact minutes. |
| `daily_cap`          | `"10h0m0s"`            | Maximum time booked per day; above it, review must acknowledge. |
| `daily_cap_enabled`  | `true`                 | `false` turns the daily cap off: no warning, and neither `sync` nor `auto` is blocked by it. |
| `description_from_commits` | `true`           | The work item text names the commits of the booked time: `ticktack sync` reads their subjects from the repository with the local `git` when it runs, with every git transport refused, so a partial clone never fetches from its remote on any git version (a commit that is not in the local object store is skipped). A commit counts for an item only when it was made during that ticket's time and its own branch names that same ticket; commits on a branch without a ticket, or on another ticket's branch, are never used, even when the time was pinned, reassigned or folded into the item, and even when a rule maps that repository to the ticket (unique subjects in the order they were made, at most 5 and 200 characters each, then `+N more`, or `+N or more` when an item has over 100 commits, of which only the first 100 are read; merge commits and `fixup!`/`squash!` commits are left out). Without commits the text stays `ABC-1 — 3 blocks`. When a commit cannot be read, an item currently booked with commit subjects keeps its last booked text until the next sync reads every commit; an item that never had commit subjects gets the summary. `false` always keeps that summary. The `[ticktack:<key>]` marker stays at the end of the text. |
| `ticket_pattern`     | `[A-Z][A-Z0-9]+-\d+`   | Regular expression that extracts a ticket id from a branch name. |
| `repo_paths`         | none                   | Repositories read by `ticktack scan` and the agent's periodic scan. Each entry is the root of one repository, as an absolute path or starting with `~/`; subdirectories are not searched. |
| `repo_roots`         | none                   | Folders whose direct subfolders are scanned like `repo_paths` entries, for example `["~/Projects", "~/StudioProjects"]`. A subfolder counts when it contains `.git`. With window-title hints they also resolve [IDE project names](#ide-projects). |
| `time_zone`          | system zone            | Time zone for day boundaries, for example `"Europe/Zurich"`.     |
| `retention_days`     | `0` (off)              | Delete the raw events of a day this many days after it, once the day is fully booked. `0` keeps all events; negative values and values above `3650` are rejected. Read [Retention](#retention) before you turn it on. |
| `[[rules]]`          | none                   | Fixed mappings with `repo` (absolute path or starting with `~/`) and `ticket` (must match `ticket_pattern`). Repeatable. |
| `[titlehint]`        | `enabled = false`      | Window-title hints; `[titlehint.projects]` maps IDE project name to repository path; with `repo_roots` set it is only needed where the [folder name differs](#ide-projects). |
| `[app_classes]`      | empty                  | Maps a macOS bundle ID of the foreground app to a class, for example `"us.zoom.xos" = "neutral"`. `work` (the default for an unlisted app) keeps the ticket; `neutral` keeps it but only as `suggested`, with the reason `foreground app class neutral`; `personal` ends the time, which is not counted and does not show as unassigned. ticktack ships no app list. Only the bundle ID is used, never a window title. Bundle IDs are matched exactly and case-sensitively, as macOS reports them (surrounding spaces are ignored); listing one app twice, also with different case, is an error. |
| `[activitywatch]`    | `enabled = false`      | `url` (default `http://localhost:5600`, loopback only) and optional `hostname`. |
| `[scan]`             | `interval = "15m"`     | Periodic git scan by the agent, once `repo_paths` or `repo_roots` is set. `"0"` is off; otherwise at least `"5m"`. |
| `[default_issue]`    | none                   | `project` (YouTrack project key for time without a ticket, for example `"GENERAL"`) and `summary` (required, for example `"Meetings / Admin"`). Turns on standard tasks (see below). |
| `[auto]`             | `enabled = false`      | `trusted_days` (default `10`), `mode` (`"gated"` default or `"autopilot"`), `autopilot_lookback_days` (default `7`, 1 to 31), `autopilot_max_day` (off unless set, for example `"12h0m0s"`; see [Autopilot](#autopilot)). An unknown `mode` is a config error, and so is an `autopilot_max_day` that is zero, negative or not a duration. |

Durations use Go syntax such as `"90s"` or `"1h30m"`. A duration of zero is rejected, except for `scan.interval` and `context_max_age`, where `"0"` means off; to turn the daily cap off, set `daily_cap_enabled = false`. Top-level keys such as `time_zone` must come before the first table (`[scan]`, `[[rules]]`, ...). Repository paths in `[[rules]]` and `[titlehint.projects]` are normalised when the config is loaded: a trailing slash is dropped and symlinks are resolved. The YouTrack token is never part of the config.

### Retention

By default ticktack keeps every raw event. With `retention_days = N` (N from 1 to 3650) the agent deletes, once a day, the raw events of a day that is older than N days **and fully booked**: re-deriving the day gives items that are all confirmed in review and booked in the ledger with the same minutes, and nothing is left unconfirmed, unassigned or stale. Any doubt keeps the events. A day older than N days that is not fully booked keeps its events until it is.

> [!WARNING]
> A cleaned day can no longer be re-derived. It is **archived and frozen**: `review`, `today`, `explain`, `sync` and `auto` refuse it with a message, because a day without events would otherwise look like a day without time and `sync` would delete the work items it booked. Overrides, the ledger, the sync history and the bookings in YouTrack stay untouched, and `undo` still reverts the last sync from the sync history. Events that arrive later for an archived day (for example from a re-scan of the git reflog) are ignored.

- The newest repository, branch and pin context before the end of a cleaned day stays, together with the last confirmation of that repository and branch by each other source, because the following day starts from them. These are not counted as deleted.
- Values from 1 to 6 are allowed but leave little time to review and correct a week. Keep `retention_days` well above the time you need to review a day, because a day that is not fully booked in time simply keeps its events until it is.
- **Retention and auto mode.** An archived day cannot be re-derived, so the trust gate judges it from what stays: its confirmations and its ledger rows. It counts towards the streak only when it has confirmations, every one was made on the day or the next, and they match the ledger rows exactly (same issue, type and minutes, nothing on either side alone). A day cleaned by retention was fully confirmed and booked, so this is the same bar as for a live day and a small `retention_days` cannot keep auto mode locked. An archived day that fails this check is skipped: it never counts and never ends the streak. A correction (reassign, discard, break, split, rule change) ends the streak at its day as before.
- A day is kept when the cleanup cannot be sure: a day above the daily cap is cleaned only after the cap was acknowledged for exactly that total, and day boundaries are calendar days in `time_zone`, so the 23 and 25 hour days of a daylight-saving change are never cleaned early.
- `ticktack purge --expired --dry-run` prints how many events and days the cleanup would delete and changes nothing. `ticktack purge --expired` runs it by hand after the same confirmation as `purge` (`--yes` skips it) and states plainly that the days cannot be re-derived afterwards.
- The agent reads the configuration anew before every run, so a changed `retention_days` takes effect at the next run (at most 24 hours later) without a restart. It cleans at start and then every 24 hours, does nothing while `retention_days` is 0 or the config cannot be loaded, skips the run while a sync or auto run holds the booking lock, and logs failures without stopping. `ticktack doctor` shows one `retention` line: off, or the number of days, and in both cases the number of archived days.

**Rule matching.** Rules (`[[rules]]` and learned rules) are deliberately simple. A repository matches that path and everything below it, on a path boundary (`/work/app` covers `/work/app/sub`, not `/work/application`). A learned rule's branch must equal the branch name exactly: there are no wildcards or globs, so `feature/*` only matches a branch literally named that. Add one rule per branch, or leave the branch out to cover the whole repository. `ticktack map` lists and edits learned rules.

---

## 🗂️ Standard tasks

YouTrack work items always belong to an issue. Time without a ticket therefore goes to a **standard task**: one catch-all issue per project plus one global fallback. Set `[default_issue]` to turn this on; add `repo_roots` to also get one task per project.

Resolution order for a block:

1. an explicit switch or an override
2. a ticket id carried by the event, then one in the branch name
3. a `[[rules]]` entry, then a learned rule
4. the standard task of the project that matches the repository's folder name
5. the global standard task from `[default_issue]`

- **Folder to project.** The folder under a `repo_roots` entry is compared with the YouTrack project **names**. Case, `-`, `_` and spaces are ignored. The project is used only when exactly one matches; otherwise the global task applies. Matching runs locally against a cached project list, so no folder name leaves the machine. `ticktack review` refreshes the list; `ticktack doctor` shows its age. Run `ticktack review` after creating or renaming a YouTrack project.
- **Creating the task.** A standard task is found by the marker `[ticktack:default-issue]` in its description, and only when you reported it. A task ticktack already knows is also looked up directly, so a search that does not list it yet does not lead to a second one. If it is missing, `ticktack sync` asks once for all projects at once: `Create standard task in: A, B, C — continue? [y/N]`. Until the task exists, review shows it as `<PROJECT>:default` and nothing is booked on it.
- **Auto mode.** `ticktack auto` creates a missing task only for a project you confirmed before. Other time stays unbooked and the digest says why.
- **Booking.** Standard task time follows the usual rules: reviewed first, booked once per issue, day and type.

> [!NOTE]
> The only data sent to YouTrack is the same as before: the project list is read and the standard task is created in your own projects. Folder names are never sent.

---

## 🛠️ Commands

|    | Command                         | What it does                                                                         |
|:--:|---------------------------------|--------------------------------------------------------------------------------------|
| 🖥️ | `ticktack agent`                | Run the presence agent in the foreground (launchd runs it for you; `--interval`).    |
| 🔁 | `ticktack agent restart`        | Reload the launchd agent when it does not run the installed binary or is not loaded, after any running booking run (`--settle DURATION`). The update job runs it for you; macOS only. See [Upgrading](#-upgrading). |
| 🤖 | `ticktack auto`                 | Book the safe blocks of a day without review once trust is earned (`--day`, `--dry-run`). |
| ⌨️ | `ticktack completion SHELL`     | Print the shell completion script (`bash`, `zsh`, `fish`, `powershell`); see [Shell completion](#shell-completion). |
| 🔄 | `ticktack config update`        | Add new options to the config as commented blocks and drop keys this version no longer knows, after a preview (`--yes`, `--dry-run`). |
| 📰 | `ticktack digest`               | Show the digest of the last auto run (stored as plain ASCII text without colour, so it stays stable). |
| 🩺 | `ticktack doctor`               | Check the setup and name the fix for each problem.                                   |
| 🔍 | `ticktack explain <N\|HH:MM>`   | Show the signal and rule behind a block (`--day`).                                   |
| 🐚 | `ticktack hook`                 | Internal: reports the working directory from the shell prompt. Hidden from help.     |
| 🔌 | `ticktack import activitywatch` | Import window and AFK events from a local ActivityWatch server (`--since YYYY-MM-DD`). |
| 🧰 | `ticktack init`                 | Set up config, token, shell hook, launchd agent and update job (`--yes`, `--url`, `--shell`, `--skip-config`, `--skip-token`, `--skip-hook`, `--skip-agent`, `--skip-alias`, `--print-snippet SHELL`). |
| 🗺️ | `ticktack map`                  | List and edit rules: `map list`, `map add --repo R [--branch B] TICKET`, `map edit ID`, `map rm ID`. |
| ⏸️ | `ticktack pause`                | Pause all capture. Time inside a pause is never stored, also not by a later scan or import. |
| 🗑️ | `ticktack purge`                | Empty the local database: events, overrides, ledger and sync history, review state, learned rules, digests, the cached project list, standard tasks, the consent to create them, the list of archived days, the autopilot holds and rejected rule suggestions (`--yes` skips the prompt). Config, token, agent and shell hook stay. |
| 🧽 | `ticktack purge --expired`      | Delete only the raw events of fully booked days older than `retention_days` (`--dry-run` prints the number of events and days without deleting; `--yes` skips the prompt). The days can no longer be re-derived. See [Retention](#retention). |
| ▶️ | `ticktack resume`               | Resume capture after a pause.                                                        |
| ✅ | `ticktack review`               | Review the day's blocks and confirm what may be booked (`--day`, `--all`).                    |
| 🔭 | `ticktack scan`                 | Read the git reflog of the repositories in `repo_paths` and store repo and branch context (`--since YYYY-MM-DD`, default: the start of the day 7 days ago). |
| 👀 | `ticktack status`               | Show what ticktack currently detects.                                                |
| 📌 | `ticktack switch TICKET`        | Attribute time to a ticket from now on; `--clear` or `switch auto` returns to detection. |
| 📒 | `ticktack sync`                 | Book the confirmed time of a day in YouTrack (`--day`, `--all`, `--dry-run`).                 |
| 📋 | `ticktack today`                | List today's blocks and totals (`--day YYYY-MM-DD`).                                 |
| ↩️ | `ticktack undo`                 | Revert the last sync.                                                                |
| 🧹 | `ticktack uninstall`            | Remove the launchd jobs, the shell hook block, the keychain token, the log file and the state files (`--yes` skips the prompt). See [Uninstall](#uninstall). |
| ℹ️ | `ticktack version`              | Print the ticktack version.                                                          |

Run `ticktack <command> --help` for details.

Every command accepts the global flag `--no-color`.

---

## 🎨 Output and colours

The interactive commands (`init`, `doctor`, `status`, `today`, `review`, `explain`, `map`, `scan`, `sync`, `auto`, `digest`, `import`, `undo`, `purge`, `uninstall`, `pause`, `resume`, `switch`) print structured output: headings, aligned tables and status lines whose glyph tells success, warning and failure apart even without colour. This is `ticktack today` as plain text:

```text
  Blocks for 2026-03-02

  #  Time         Ticket        Tier      Reason
  1  08:00-08:40  ABC-7         explicit  ticket ABC-7 found in branch "ABC...
  2  09:30-09:50  (unassigned)  unknown   no ticket in branch and no rule f...

  Totals
  Ticket        Time  Raw
  (unassigned)   15m  21m
  ABC-7          45m  41m

  Total  1h
  !  OVER DAILY CAP (30m0s)
```

| Situation                                   | Behaviour                                                          |
|---------------------------------------------|--------------------------------------------------------------------|
| 🖥️ Output is a terminal                     | Colours are on.                                                    |
| 🔀 Output is piped or redirected            | No colour and no ANSI escape codes; the text is stable for scripts. |
| 🚫 `--no-color`, `NO_COLOR` non-empty, `TERM=dumb` | Colours are off.                                                   |
| 🔤 Locale is not UTF-8 or unset, or `TERM=dumb` | ASCII glyphs and frames (`+`, `!`, `x`, `i`) instead of Unicode symbols. |
| 📏 Width                                    | Follows the terminal, capped at 100 columns; 78 when the output is not a terminal. Long reasons in `review` and `digest` are never cut: they wrap onto indented lines under their row. On a narrow terminal `review` also moves tier and state below the row. Text is measured in terminal cells, so wide characters stay aligned. |

`ticktack agent`, `ticktack hook` and `ticktack version` keep their plain output: the agent writes a log and the hook runs at every shell prompt.

---

## 🧩 Optional integrations

All of these are **off by default** and can be enabled independently.

| Integration         | How to enable                                                       | Notes                                                                 |
|---------------------|---------------------------------------------------------------------|-----------------------------------------------------------------------|
| 🐚 Shell hook       | Keep the hook step in `ticktack init` (zsh, bash, fish).            | The source of repository and branch context: at each prompt it records the repository root and branch. Without it, context comes from `ticktack scan`, manual pins (`ticktack switch`), window-title hints or the ActivityWatch import. Managed block in your rc file. The same block holds the optional `tt` alias, see [The `tt` alias](#the-tt-alias). |
| 🔭 Git reflog scan  | List repositories in `repo_paths`, then run `ticktack scan`. The agent then scans at start and every 15 minutes; change this with `[scan] interval` (for example `"30m"`) or turn it off with `"0"`. | Works for repositories used without a shell prompt, such as IDE git, and fills gaps afterwards. Reads only the HEAD reflog (read-only `git`, no hooks, no writes); stores repo, branch, ticket hint from the branch name and timestamp, never commit messages or file contents. Scanning again changes nothing; the agent skips scans while capture is paused. `ticktack doctor` checks each path. |
| 🪟 Window-title hints | `[titlehint] enabled = true`, plus `repo_roots` or a project-to-repository map. | Needs the macOS window-title permission (System & App Protection Override, before macOS 27.3: Accessibility) and, before 27.3, Automation (System Events); a Homebrew install keeps them across upgrades (see [Upgrading](#-upgrading)). Titles are parsed in memory for a project hint and never stored. See [IDE projects](#ide-projects). |
| 🔌 ActivityWatch import | `[activitywatch] enabled = true`, then `ticktack import activitywatch`. | Talks only to a loopback server.                                |
| 🤖 Auto mode        | `[auto] enabled = true`, then `ticktack auto`.                      | Guarded by the trust gate below.                                      |
| 🛫 Autopilot        | `[auto] enabled = true` and `mode = "autopilot"`.                   | Opt-in alternative to the trust gate: the agent books completed days itself, every 30 minutes. See [Autopilot](#autopilot) below. |

> [!IMPORTANT]
> **The trust gate.** Auto mode unlocks only after the last `trusted_days` (default 10) consecutive reviewed days were confirmed **without a single correction**. A later correction locks it again. Even when unlocked it books only `explicit` and `rule` blocks (unlike the [autopilot](#autopilot), which also books uncertain time on the standard task), skips any item that contains lower-tier time, and does not book a day above the daily cap. There is no background scheduler: run `ticktack auto` yourself or from your own cron or launchd job. Each run prints a digest (`ticktack digest` shows it again) and `ticktack undo` reverts it.

#### IDE projects

With window-title hints enabled, ticktack reads the project name from the title of the frontmost IDE window: JetBrains IDEs, Android Studio, VS Code, VS Code Insiders, VSCodium, Code - OSS, Cursor, Antigravity, Antigravity IDE and Xcode. It expects the default window title of the IDE; with a changed window title setting the name can be missed or wrong. Antigravity IDE puts the project first (`project — file`), so only that first part is read and a ticket ID in a file name is ignored. The name leads to a repository in this order:

1. An entry in `[titlehint.projects]` always wins.
2. Otherwise the repository below `repo_roots` whose folder name is exactly the project name (case-sensitive). Only direct subfolders with `.git` count; `repo_paths` entries are not searched. If two roots hold a repository of that name, none is chosen.

An unknown or ambiguous name gives no repository. A ticket ID in the project name still counts. The repository is resolved like any other: it can reach tier `rule` through a repo rule or a standard task, and auto mode then books it.

> [!NOTE]
> While the IDE is in front, its repository wins over the one your shell is in. If you work in a Git worktree in the shell and the IDE has the main folder open, the time goes to the main folder, not to the worktree's branch.

#### Autopilot

If you would rather not review every day, opt in explicitly. The default is `mode = "gated"`, the behaviour described above; autopilot is never on by default and never switches itself on.

```toml
[auto]
enabled = true
mode = "autopilot"
autopilot_lookback_days = 7   # optional, 1 to 31
# autopilot_max_day = "12h0m0s"   # optional, off unless set
```

- **Who runs it.** The agent, itself: once shortly after it starts and then every 30 minutes (fixed). It reads the configuration before every run, so a change takes effect without a restart. It needs the YouTrack token in the keychain, the same as `ticktack sync`.
- **Which days.** Completed days only, that is days before today in your configured time zone, going back `autopilot_lookback_days` days, oldest first. Today's open day is never booked.
- **What it books.** All presence time of a completed day, without the trust gate. Time on `explicit` and `rule` blocks (presence and context time) stays on its ticket. All other presence time, that is `learned`, `suggested` and `unknown` blocks and time without a ticket, is booked as *uncertain time* on the standard task of `[default_issue].project`; an item with mixed tiers is split. Idle time without presence is never booked. The daily cap applies only while `daily_cap_enabled` is true, and a day above the cap is not booked. Bookings go through the idempotent ledger, so a day it already booked is a no-op unless the day changed.
- **Long days.** By default the daily cap (`daily_cap`, `"10h0m0s"`) is on, so a day over 10 hours is booked only with `daily_cap_enabled = false`. The autopilot then books days of any length, unless you set `autopilot_max_day`, a limit for the autopilot alone (a duration above zero, such as `"12h0m0s"`; remove the line to turn it off). A day whose rounded total, including time without a ticket, is above the limit is left as it is: nothing is booked, changed or deleted, no standard task is created, and existing bookings stay. The digest names the day, its total and the limit. Confirm the day with `ticktack review --day YYYY-MM-DD` as usual and book it with `ticktack sync --day YYYY-MM-DD`; neither command looks at this setting. The limit applies to every autopilot run, including `ticktack auto --day`, and independently of `daily_cap`. Gated mode ignores it.
- **Uncertain time needs `[default_issue]`.** Without it the autopilot skips uncertain and unassigned time as before and leaves it for `ticktack review`. If the standard task does not exist yet and you did not give consent in `ticktack sync`, the autopilot never creates it unasked: it skips that time, and the tickets it already booked stay. The digest lists where the uncertain time came from, for example `uncertain time on standard task: YOU3-53 180m, no ticket 105m`.
- **What it leaves alone.** A day is yours, and never touched, when you confirmed or corrected something in `ticktack review` on it (a session that only looked at the day does not count). The autopilot records no confirmations itself, so the days it booked stay its own and are re-checked on every run; a correction you make in review does not lock it for other days. Archived days (see [Retention](#retention)) are skipped.
- **Pauses and errors.** Nothing runs while capture is paused or another booking run holds the lock. A failure (no token, YouTrack unreachable, a database read error) is logged once per run to the agent log, without the token, and retried at the next run. Everything that can be checked before booking (reading the database, the day, the token and the sink) fails before anything is sent. Booking itself goes item by item without a transaction, so items already booked on a day that then fails stay booked, and the next run completes the rest through the idempotent ledger without duplicating anything.
- **Digest.** A run that books, changes or fails something, or finds a day above `autopilot_max_day`, stores a digest (once for an unchanged day). A quiet run stores nothing, so `ticktack digest` shows the last run that had news, and a failure that repeats unchanged on every run is stored once. `ticktack doctor` shows the failure when that last digest reported failed or unsent items. Days the autopilot skipped because you undid them are named in the agent log and in the output of a hand run as `held (undone by you)`.
- **Undo sticks.** `ticktack undo` reverts the last run, which is one day. While the autopilot is on, undo also holds every completed day of that run, and the autopilot skips a held day. The hold ends when you book the day again with `ticktack auto --day YYYY-MM-DD` (a dry run keeps it, and so does a day above `autopilot_max_day`, which is not booked) or when you confirm the day in `ticktack review` (then it is your day anyway).
- **By hand.** With autopilot on, `ticktack auto` does one pass over the same days (`--dry-run` prints the plan). `ticktack auto --day YYYY-MM-DD` books that one completed day, also when you reviewed it or it is held; today and future days are refused. On a day you reviewed or booked yourself it keeps the old behaviour: uncertain time is skipped and nothing of yours is moved or deleted. The move to the standard task applies only to days the autopilot owns.
- **Switch it off.** Set `mode = "gated"` or `enabled = false`. `ticktack doctor` shows an `autopilot` line: off, gated or active, with the lookback, whether uncertain time is booked on the standard task or skipped for lack of `[default_issue]`, the `autopilot_max_day` limit when one is set, and the age of the last digest.

What the trust gate counts:

| | Case | Effect on the streak |
|:--|:--|:--|
| ✅ | Every item with a ticket is confirmed with the minutes it has now, on that calendar day or the next one (in your configured time zone). | The day counts. |
| ⏭️ | An item is unconfirmed, or its minutes changed after you confirmed it. | The day does not count until you confirm it again in time. |
| ⏭️ | The day was confirmed later with `ticktack review --day`. | Valid for booking, but the day does not count. |
| ⏭️ | Unassigned time or an idle gap stays open, or you give it a ticket, split it, mark it as a break or discard it. | No correction: the day still counts once its items are confirmed. |
| ⏭️ | `ticktack switch`. | No correction: it is information given in advance. |
| ❌ | Time that already had a ticket is reassigned, discarded, marked as a break or split. | Correction: the streak ends at that day. |
| ❌ | `ticktack map add`, `edit` or `rm`. | Correction on the day of the change: the streak ends there. |

Days without a review and days booked by auto mode are skipped: they neither count nor end the streak.

---

## 🔐 Privacy

- Never stored: window titles, screenshots, keystrokes, file contents. Titles may be parsed in memory for a project hint only.
- `ticktack scan` runs the local `git` binary read-only on your configured repositories and keeps only repo, branch, ticket hint and timestamp.
- Commit subjects are never stored with events. With `description_from_commits` (on by default), `ticktack sync` and `ticktack auto` read the subjects of the commits made during the booked time from the repository, with the local `git` and no network, and send them to YouTrack as the work item text. The booked text, and the text it replaced, is kept in the local sync history (`sync_entries`) so `ticktack undo` can restore it; that is the only place a subject is stored, and `ticktack purge` empties it. Set `description_from_commits = false` to book the short summary instead.
- Network calls go only to the configured YouTrack instance (`sync`, suggestions in `review`, `doctor`, the token check in `init`) and, if enabled, to ActivityWatch on loopback. No telemetry.
- The database, the log file and their directories are readable by your user only (files `0600`, directories `0700`). The database runs in WAL mode, so `events.db-wal` and `events.db-shm` appear next to it while it is in use; they hold the same data, carry the same `0600` mode and are removed with the database file when you delete the data directory. `ticktack purge` empties the tables and leaves no events behind in them. The bundled SQLite (3.54.1 in `modernc.org/sqlite` v1.62.0) contains the fix for the WAL-reset bug (3.51.3, backports 3.44.6 and 3.50.7); a test fails if a driver update falls below it.
- The YouTrack token lives in the OS keychain, never in the config, environment files or logs.
- Nothing is booked without your review, unless you enabled auto mode: either gated by the trust gate (default) or as the explicit opt-in [autopilot](#autopilot), in which the agent books completed days itself (uncertain time on the standard task of `[default_issue]`) and still never touches today, a paused period or a day you confirmed. The autopilot talks only to your YouTrack instance, like `ticktack sync`.
- Raw events are kept until you delete them, unless you set `retention_days`: then the agent deletes the events of fully booked days older than that many days (see [Retention](#retention)). Those days can no longer be re-derived.
- `ticktack pause` stops all capture until `ticktack resume`. The paused time stays out for good: `ticktack scan`, the agent's periodic scan and `ticktack import activitywatch` drop every event whose timestamp lies inside a pause, also when they run after the resume. A pause that is still running counts until now. A gap in presence (for example from an ActivityWatch import) that reaches into a pause is cut at the pause, so its paused part is not stored either. If the pause marker file is damaged, `ticktack resume` still ends the pause and tells you; the pause then starts at the file's modification time, so time before that may not be protected.
- `ticktack purge` empties every table of the local database, including the consent that lets auto mode create a standard task. Afterwards auto mode asks again.
- `ticktack uninstall` removes the launchd jobs, the shell hook, the keychain token, the log file and the state files.

> [!NOTE]
> To leave paused time out later, ticktack keeps the start and end of every pause in `pause-intervals` in the state directory. The file holds timestamps only. `ticktack purge` does not delete it, so a scan after a purge cannot read paused time back from the git reflog. Events stored before a pause began are not removed by it.

---

## 🧑‍💻 Development

```sh
make build    # CGO_ENABLED=0 go build -> bin/ticktack (VERSION=x.y.z sets the version)
make test     # CGO_ENABLED=0 go test ./...
make lint     # golangci-lint run ./...
```

| Path              | Role                                                             |
|-------------------|------------------------------------------------------------------|
| `cmd/ticktack/`   | Entrypoint.                                                      |
| `internal/cli/`   | Command tree and all user-facing strings.                        |
| `internal/render/` | Colours, glyphs, tables and layout shared by the commands.      |
| `launchd/`        | Renders and reads the launchd job definitions of the presence agent and the update job. |
| `internal/agentstate/` | Records which binary the agent runs, to detect an upgrade.  |
| `internal/release/` | Tests of the release configuration (the formula's caveats; needs `ruby`, skipped without it). |
| `internal/collector/` | Event sources: presence, window-title, ActivityWatch.   |
| `internal/resolver/`, `internal/sessionizer/` | Pure functions that attribute tickets and build blocks. |
| `internal/store/`, `internal/ledger/` | SQLite storage (pure Go, no CGO) and the booking ledger. |
| `internal/sink/`, `internal/youtrack/` | The booking target and its YouTrack client.      |
| `internal/config/`, `internal/paths/`, `internal/token/` | Config loading, file locations, keychain access. |
| `internal/event/`, `internal/localday/`, `internal/ticketid/` | The event model, local calendar-day boundaries and ticket-id matching. `localday` and the shared interfaces use `cloud.google.com/go/civil.Date`: the dependency stays because only that subpackage is compiled and a custom date type would add risk at date boundaries. |
| `internal/review/`, `internal/suggest/`, `internal/explain/`, `internal/auto/` | Review flow, ticket suggestions, block explanations and auto mode. |
| `internal/retention/` | The retention cleanup: decides which days are fully booked and archives them. |
| `internal/reporoots/`, `internal/shellhook/` | Repository discovery under `repo_roots` and the shell-hook snippets. |
| `internal/logfile/`, `internal/runlock/`, `internal/loopback/` | Rotating log, single-run lock and the loopback-only address check. |

Tests are table-driven and the YouTrack client is tested against an `httptest` server; no test talks to a real YouTrack instance.

### Continuous integration

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) runs on every pull request and on pushes to `main`. It needs no secrets and never talks to YouTrack; the `e2e` build-tag test is not run.

| Job name               | Check                                                  |
|------------------------|--------------------------------------------------------|
| `lint`                 | `golangci-lint` (version pinned in the workflow) on Linux |
| `lint-macos`           | the same lint with `GOOS=darwin`, the only run that analyses the darwin-only files (advisory, not required) |
| `test (macos-latest)`  | `make test` (`CGO_ENABLED=0 go test ./...`), then `go test -race ./...` on macOS |
| `test (ubuntu-latest)` | the same tests and race run on Linux, to catch portability issues |
| `build`                | `make build` for macOS (cross-compiled on Linux)       |
| `tidy`                 | `go mod tidy -diff` fails when `go.mod`/`go.sum` drift |

Register `lint`, `test (macos-latest)`, `test (ubuntu-latest)`, `build` and `tidy` as required status checks when protecting `main`. `make test-race` runs the race tests locally.

#### Optional self-hosted runners

All CI jobs can run on self-hosted runners instead of GitHub-hosted ones: `test (macos-latest)` on a Mac, every other job on a Linux runner (`lint-macos` and `build` compile for macOS with `GOOS=darwin`). By default they do not. The maintainer opts in with the repository variable `USE_LOCAL_RUNNER` (Settings → Secrets and variables → Actions → Variables):

| Situation | Linux jobs | `test (macos-latest)` |
|-----------|------------|------------|
| `USE_LOCAL_RUNNER` is unset or not `true` | `ubuntu-latest` | `macos-latest` |
| `USE_LOCAL_RUNNER=true`, push to `main` or pull request from a branch of this repository | self-hosted: `self-hosted`, `local`, `docker`, `debian` | self-hosted: `self-hosted`, `macOS`, `ARM64` |
| `USE_LOCAL_RUNNER=true`, pull request from a fork | `ubuntu-latest` | `macos-latest` |
| `USE_LOCAL_RUNNER=true`, pull request from Dependabot | self-hosted Linux | `macos-latest` |

`docs-drift` and the release workflow always use GitHub-hosted runners; the release workflow holds the `HOMEBREW_TAP_GITHUB_TOKEN` secret. If a self-hosted runner is offline, set the variable to `false`, otherwise the jobs wait for it. This moves the jobs of both runners to GitHub.

The Linux runner needs Go build tools (`gcc` for `go test -race`) and no Docker. On it, the `test` job puts the temporary test files into `/dev/shm`, because most tests write SQLite databases and a slow disk makes them many times slower. It needs 32 MB free there, otherwise the job warns and uses the disk. Packages whose tests run scripts from a temporary directory stay on disk, because `/dev/shm` is usually mounted `noexec`.

The Mac runner needs the Xcode Command Line Tools. Its job does not use the Actions cache: point `GOPATH`, `GOMODCACHE` and `GOCACHE` in the runner's `.env` file to directories of its own, so jobs stay out of your personal caches.

> [!WARNING]
> A job on a self-hosted runner runs the repository's code on that machine, and this repository is public. The condition in `ci.yml` only routes trusted runs to the runner; it is **not** a security boundary, because a pull request can change the workflow file itself. The protection is server-side:
>
> - Keep the Actions setting *Require approval for all outside collaborators* (Settings → Actions → General).
> - Register the Linux runner as ephemeral and recreate its container for every job. Do not share caches or volumes (`GOCACHE`, `GOPATH`, the work directory) between jobs, so a pull request cannot leave anything behind for a later run on `main`.
> - The Mac runner is **not** ephemeral: it runs directly on the machine as its user and keeps its caches and work directory. A job can read that user's files and can leave something behind for a later run. Accept this only if everyone who can push a branch is trusted with that machine.
> - Do not mount the Docker socket into a runner that does not need it: access to the socket is root-equivalent on the host. The jobs here need no Docker.
> - Register the Linux runner with a fine-grained personal access token limited to this repository, with only the *Administration: read and write* permission that runner registration needs. The token belongs to the runner's own setup outside this repository: it is not a repository secret and no job receives it. Rotate it if it ever reaches a job or a log.
> - Consider `CODEOWNERS` for `.github/workflows` so a change to the workflows needs the maintainer's review.

[`.github/workflows/docs-drift.yml`](.github/workflows/docs-drift.yml) also runs on every pull request. It uses [doc-drift-checker](https://github.com/JtheGunner/doc-drift-checker) to flag README sections whose code changed while the section did not, and reports them as annotations. It never fails the build, so its `docs-drift` job is advisory and not a required check. Configuration lives in [`.docdrift.yaml`](.docdrift.yaml). To run it locally against `main`:

```sh
go install github.com/JtheGunner/doc-drift-checker/cmd/doc-drift-checker@v0.2.3
doc-drift-checker check --base origin/main
```

### Releasing

For the maintainer. Releases are built by [GoReleaser](https://goreleaser.com) from [`.goreleaser.yaml`](.goreleaser.yaml).

1. Move the `Unreleased` entries in `CHANGELOG.md` under a new version heading with the date and commit.
2. Tag the commit: `git tag vX.Y.Z && git push origin vX.Y.Z`.

Pushing a tag that matches `v*` starts [`.github/workflows/release.yml`](.github/workflows/release.yml). The workflow runs only in the `JtheGunner/ticktack` repository. It runs on a GitHub-hosted macOS runner, never on a self-hosted one, and imports the signing certificate into a temporary keychain that it deletes afterwards. It checks out the full history, sets up the Go version from `go.mod` without a build cache and runs `goreleaser release --clean`. Only the release job holds the `contents: write` permission; the workflow is read-only otherwise.

GoReleaser first runs `go mod tidy` and `go test ./...` (the `before` hooks), so a failing test stops the release. It then builds the binaries, publishes the GitHub release and pushes the Homebrew formula. The workflow needs three repository secrets: `HOMEBREW_TAP_GITHUB_TOKEN`, a token with write access to `JtheGunner/homebrew-tap`; `SIGNING_P12`, the certificate with its private key as a base64-encoded `.p12`; and `SIGNING_P12_PASSWORD`, its password. The workflow's own `GITHUB_TOKEN` publishes the GitHub release.

Each build is packaged as `ticktack.app` and signed by [`scripts/bundle-app.sh`](scripts/bundle-app.sh), so releasing needs macOS. `CODESIGN_IDENTITY` names the certificate; anything but the release certificate stops the release before it publishes. Never change that certificate or the bundle ID `li.wuermli.ticktack`: every user would have to grant the permissions again.

The release contains darwin arm64 and amd64 archives (`tar.gz` with `ticktack.app`, `LICENSE`, `README.md`, `CHANGELOG.md` and `examples/config.toml`) and `checksums.txt`. GoReleaser does not generate release notes; they are maintained by hand in `CHANGELOG.md`.

To release from your machine instead, check out the tagged commit with a clean working tree, export a GitHub token as `GITHUB_TOKEN`, the tap token as `HOMEBREW_TAP_GITHUB_TOKEN` and `CODESIGN_IDENTITY="ticktack Local Signing"` on a Mac that holds the certificate, then run `goreleaser release --clean`. `goreleaser release --snapshot --clean` is a dry run that publishes nothing and signs ad hoc without an identity.

---

## 🤝 Contributing

Contributions are welcome.

- **Report an issue:** open one on [GitHub](https://github.com/JtheGunner/ticktack/issues) with the output of `ticktack version` and `ticktack doctor`. Remove anything private first.
- **Propose a change:** open an issue to discuss it, then a pull request from a branch.
- **Run locally:** `git clone https://github.com/JtheGunner/ticktack.git`, then `make test` and `make lint`. Run `gofmt`, `go vet`, `golangci-lint run` and `go test ./...` before opening a pull request; CI runs the same checks (see [Continuous integration](#continuous-integration)).
- **Conventions:** code, comments and commit messages in English; commits follow Conventional Commits (`feat:`, `fix:`, `docs:`, ...). Changes must keep the privacy guarantees above.

---

## 📝 Changelog

Release notes live in [`CHANGELOG.md`](CHANGELOG.md).

---

## 📄 License

Released under the **MIT License**. See [`LICENSE`](LICENSE).

<div align="center">
<sub>Track less. Book what is true.</sub>
</div>
