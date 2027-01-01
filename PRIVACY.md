# Privacy policy — capcom

*Last updated: 2026-12-22. Applies to the capcom command-line tool from version 0.19.1 onward,
however it is installed (Homebrew, Scoop, winget, `go install` or a release archive).*

capcom is an open-source, git-native issue tracker that runs on your computer. It is published
by Airic Lenz (https://github.com/airiclenz) under the MIT licence.

## In short

- capcom collects nothing for its author. It has no account, no telemetry, no analytics and no
  crash reporting, and its author runs no server for it.
- capcom never connects to its author or to any third party. It uses the network only for two
  features you start yourself, a message board (`capcom board`) and the browser UI
  (`capcom ui --web`), and only between the computers you choose.
- What leaves your computer is up to you. capcom never commits, pushes or fetches. Issues and
  notes reach other people when you commit and push them with git, and board messages reach the
  sessions you give the board's address to.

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
- While `capcom ui --web` or `capcom board open` runs, a record of that server: `ui-web.json` or
  `board.json`. It holds the process id and start time, the address and the access token in clear,
  and names an empty lock file beside it. Both are removed when the server stops, or, after a
  crash, by the next capcom command that reads the record. If you delete the record by hand and the
  server then crashes, the empty lock file stays; you can delete it.
- If a worktree joined a board, `board-join.json`: the board's address with its access token in
  clear, the names used there, for each how many messages were received and are unread and when
  that was last seen, and the process id, start time and a hash that identifies the computer that
  serves the board, made from its host name and, on Linux, its process and time namespaces. These three records are readable only by you (mode 0600).

**In memory only:** the messages on a board, the names of its participants and how far each has
read. They live in the `capcom board open` process and are gone when it ends; capcom writes none
of them to disk, apart from what `board-join.json` holds.

**In your browser (only if you use `capcom ui --web`):** one session cookie with the server's
access token, which the browser sends to 127.0.0.1 or localhost only.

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

capcom makes no update check, sends no telemetry and calls no AI model or other service. It
shares nothing with its author or with any third party. It uses the network in these cases only:

- **`capcom ui --web`** serves the UI to a browser. It listens on your own computer only
  (127.0.0.1) and admits a browser only with the access token.
- **`capcom board open`** serves a message board. It too listens on 127.0.0.1 unless you name
  another address with `--listen`. The connection is then plain HTTP: anyone who can see the
  traffic can read the messages and the access token. For another computer, an SSH tunnel is the
  safer way.
- **The other `capcom board` commands except `leave`, and the Board tab of `capcom ui`,** connect to the board
  this worktree joined, at the address you gave. They send the access token, the name used and
  the messages you or your agent post. Joining also sends a hash of your host name and the
  worktree's path, which keeps two sessions from sharing one name; the board answers with the
  names on it and the serving process described above. Everyone with the address can read every
  message on the board.

Four things can move data off your computer, all under your control:

- **Boards and the browser UI.** Messages go to every participant, on whichever computer each one
  runs. If you open the browser UI from another computer, through an SSH tunnel of yours, what it
  shows goes there.
- **git.** Issues and notes are files in your repository. When you commit and push, they go to
  wherever your remote is hosted, under that host's terms. In a partial clone, git itself may
  fetch missing objects from your remote while capcom reads the repository; capcom does not
  start that.
- **Your coding agent.** If a coding agent (such as Claude Code or apogee) runs capcom, the
  agent sees capcom's output and may send it to the AI model it uses. That output includes board
  messages and, from `capcom prime`, `capcom ui --web` and some `capcom board` commands, the address
  of a running board or browser UI with its access token. That is governed by the agent's and the model
  provider's own policies.
- **Clipboard.** Copying in `capcom ui` puts text on your clipboard; over an SSH session the
  terminal copy sequence (OSC 52) can carry it to the computer at the far end.

## Retention and deletion

capcom keeps data until you delete it; it has no automatic expiry.

- Delete one issue or note with `capcom rm <id>` or `capcom know rm <id>`. Closing an issue
  moves it to `.capcom/issues-closed/`; it does not delete it.
- Copies you have committed remain in your git history and on any remote you pushed to; removing
  them is a git operation.
- `capcom board leave` removes a worktree's record of a board, and `capcom board close` ends the
  board with all its messages.
- Delete `<git-dir>/capcom/` to remove the index, the lock records and the board and browser UI
  records (release any lock you hold and stop any server first), and the `capcom` folder in your configuration folder to remove `capcom ui`
  preferences.
- Uninstalling the capcom program does not delete these files; remove them as above.

## Security

capcom's data is ordinary files with your user account's permissions; lock tokens and the access
tokens of boards and the browser UI are written readable only by you. An access token is made at
random for each server and is worthless once that server stops. capcom stores no passwords, API
keys or other credentials of yours. Do not write secrets into issues or notes: they are meant to
be committed and shared; nor into board messages, which every participant can read.

## Your choices

capcom needs no consent to operate because it collects nothing and transmits nothing to its author
or to third parties. You decide what goes into issues and notes, whether to commit and push them,
and when to delete them. You also decide whether to use a board and who gets its address. Lock
records, the `capcom ui` files and the board records are only created when you use those features.

## Changes and contact

Changes to this policy are made in this file, and its history is public in the repository.
Questions: open an issue at https://github.com/airiclenz/capcom/issues. Security reports: see
[SECURITY.md](SECURITY.md).
