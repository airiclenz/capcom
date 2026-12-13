# Privacy policy — capcom

*Last updated: 2026-12-13. Applies to the capcom command-line tool from version 0.19.1 onward,
however it is installed (Homebrew, Scoop, winget, `go install` or a release archive).*

capcom is an open-source, git-native issue tracker that runs on your computer. It is published
by Airic Lenz (https://github.com/airiclenz) under the MIT licence.

## In short

- capcom collects nothing for its author. It has no account, no server, no telemetry, no
  analytics and no crash reporting.
- capcom opens no network connections of its own. Everything it reads and writes stays on your
  computer, in your repository and its git directory.
- What leaves your computer is up to you. capcom never commits, pushes or fetches. Issues and
  notes reach other people only when you commit and push them with git.

## What capcom accesses

capcom reads the files under `.capcom/` in the repository where you run it, its own index and
lock files under the git directory, and the output of read-only `git` commands (such as
`git rev-parse`, `git ls-files` and `git config user.name`). It runs no git command that
writes to the repository or contacts a remote.

## What capcom stores, and where

**In your repository, under `.capcom/` (meant to be committed with your code):**

- Issues and Knowledge Notes as plain markdown files, containing whatever you or your coding
  agent write in them.
- Each Log entry on an issue records an author name and a date. The name comes from `--author`,
  the `GIT_AUTHOR_NAME` environment variable, `git config user.name` or your operating-system
  user name, in that order. capcom never reads or writes an email address.
- Issues record when they were created and closed, and the reason given for closing.

**In the repository's git directory (never committed, local to your machine):**

- A search index, `<git-dir>/capcom/index.db` (with `-wal` and `-shm` files). It holds a copy
  of the issue and note text, including Log author names, so that searches are fast. You can
  delete it at any time and capcom rebuilds it from the markdown files.
- Tree lock records under `<git-common-dir>/capcom/locks/`, written only when you or an agent
  take a lock (`capcom lock acquire`, `capcom start`). A record holds the lock's purpose, the
  holder (by default `user@host`), your computer's host name and operating-system user name,
  the branch, timestamps and the process id of the session holding the lock. The lock token is
  kept in a separate file readable only by you (mode 0600); the record holds only its hash.
- A random worktree id (linked worktrees only) and, if you use `capcom ui`, the last tab and
  selected issues.

**In your user profile (only if you use `capcom ui`):**

- `config.yaml` and `state.yaml` in your configuration folder (`%AppData%\capcom` on Windows,
  `~/.config/capcom` on Linux, `~/Library/Application Support/capcom` on macOS), holding only
  colour theme and layout preferences.

**Only when you ask for them:** `capcom init` options can add agent session hooks (for example
`.claude/settings.json`) and a `.gitattributes` merge-driver entry to your repository;
`capcom agents` writes a marked block into `AGENTS.md`; `capcom export` writes a static HTML
site to a folder you choose. capcom never changes your git configuration; it prints the
`git config` commands for you to run yourself.

## Network and sharing

The capcom program makes no network connections: no update check, no telemetry, no calls to
any AI model or other service. capcom shares nothing with its author or with any third party.

Two things can still move data off your computer, both under your control:

- **git.** Issues and notes are files in your repository. When you commit and push, they go to
  wherever your remote is hosted, under that host's terms. In a partial clone, git itself may
  fetch missing objects from your remote while capcom reads the repository; capcom does not
  start that.
- **Your coding agent.** If a coding agent (such as Claude Code or apogee) runs capcom, the
  agent sees capcom's output and may send it to the AI model it uses. That is governed by the
  agent's and the model provider's own policies.
- **Clipboard.** Copying in `capcom ui` puts text on your clipboard; over an SSH session the
  terminal copy sequence (OSC 52) can carry it to the computer at the far end.

## Retention and deletion

capcom keeps data until you delete it; it has no automatic expiry.

- Delete one issue or note with `capcom rm <id>` or `capcom know rm <id>`. Closing an issue
  moves it to `.capcom/issues-closed/`; it does not delete it.
- Copies you have committed remain in your git history and on any remote you pushed to; removing
  them is a git operation.
- Delete `<git-dir>/capcom/` to remove the index and lock records (release any lock you hold
  first), and the `capcom` folder in your configuration folder to remove `capcom ui`
  preferences.
- Uninstalling the capcom program does not delete these files; remove them as above.

## Security

capcom's data is ordinary files with your user account's permissions; lock tokens are written
readable only by you. capcom stores no passwords, API keys or other credentials. Do not write
secrets into issues or notes: they are meant to be committed and shared.

## Your choices

capcom needs no consent to operate because it collects and transmits nothing. You decide what
goes into issues and notes, whether to commit and push them, and when to delete them. Lock
records and the `capcom ui` files are only created when you use those features.

## Changes and contact

Changes to this policy are made in this file, and its history is public in the repository.
Questions: open an issue at https://github.com/airiclenz/capcom/issues. Security reports: see
[SECURITY.md](SECURITY.md).
