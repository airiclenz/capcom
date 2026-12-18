---
title: "ADR 0026 rejected options: document or integrate MCP Agent Mail, agmsg, a spool that reopens a board, hand-off, a separate user token, TLS"
labels: [background]
---

- **Document MCP Agent Mail.** The cheapest route and the closest fit, but every capcom user would
  install and run a second server, agents would poll it with no blocking wait, it writes hooks and a
  marker into repositories, and its licence carries a rider.
- **Integrate MCP Agent Mail** (capcom shells out to `am` for unread counts and references). It
  keeps all of the above and adds a dependency on an outside binary's command line.
- **agmsg.** Fails across machines safely: its sync server has no authentication.
- **Try both tools hands-on first.** The issue asked for it; the owner judged the README evidence
  enough, since each tool fails a need on documented behaviour.
- **A spool so a board can be reopened.** More state under the git directory and cleanup rules,
  against the issue's decision that boards are ephemeral.
- **Hand-off to another participant.** A migration protocol and a new address across machines,
  for a board that holds nothing lasting.
- **A separate user token.** The host agent sees every line `open` prints, so it would keep out the
  other agents but never the host; names stay labels and the base-set Note carries the rule.
- **TLS for a non-loopback listen.** Self-signed certificates and fingerprint pinning for a path the
  SSH tunnel already covers.
