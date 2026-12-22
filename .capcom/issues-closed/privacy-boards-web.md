---
title: The privacy policy and two manual answers deny the servers capcom now has
status: done
type: bug
priority: 1
created: 2026-12-22T08:51:52Z
closed: 2026-12-22T10:31:42Z
reason: "Fixed in 6f68af2: PRIVACY.md, README.md, the FAQ and two manual pages describe what boards and the web UI serve, connect to and store; the statements were checked against the code by two separate readers."
---

`PRIVACY.md`, which the winget listing links, says capcom has no server, opens no network
connections and stores no credentials. `README.md` and `docs/site/getting-started/faq.md` say it
makes no network calls. `capcom board` and `capcom ui --web` made that false: they run a server,
board commands connect to the address they are given, `--listen` sends messages in clear over plain
HTTP, and three records under the git directory hold access tokens.

## Acceptance

- No statement in these files, or elsewhere in the docs, is false for boards and the web UI.
- `PRIVACY.md` says what each of the three records holds, when a connection is made and by which
  command, and that messages live only in memory.
