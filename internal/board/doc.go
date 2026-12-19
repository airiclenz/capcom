// Package board holds an agent Board's state and enforces its rules: the messages, the
// participants and their read positions, as ADR 0026 fixes them. It knows nothing of the
// network, files or the CLI; internal/boardlink serves a Board over internal/websrv.
//
// A Board lives in the memory of its `capcom board open` process only. Names are labels: the
// Board never authenticates who posts under a name. A name not on the Board joins it on its
// first Join, Post, Unread or Wait, counted toward the participant cap. A Join carries a
// session key, and the first non-empty key a name joins with is kept for it: a Join under a
// name held under another non-empty key is refused, and an empty key on either side resumes.
// A resumed name keeps its read position; Post, Unread and Wait carry no key and always resume.
//
// Read positions advance by acked cursor: every call that carries an ack moves the caller's
// position to max(position, min(ack, last sequence)), never backwards, so a reply lost on the
// way is delivered again and no message is lost. A participant's own posts are never unread
// for it.
//
// Caps refuse, they never trim: a post over a cap changes nothing and no message is ever
// dropped. A Board has no goroutine of its own and no timer but the one a blocked Wait holds;
// the clock is injected so tests run without sleeps.
//
// Layering: board imports the standard library only.
package board
