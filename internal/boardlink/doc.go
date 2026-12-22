// Package boardlink is the wire between a capcom board and its participants: it serves a
// board.Board as websrv routes and offers a Client for the same routes, so the server and the
// CLI share one definition of the paths, parameters, replies and error codes.
//
// The wire format, all of it behind websrv's AuthBearer:
//
//   - POST /join?name=&key=&ack=         -> {"participants":[...],"unread":N,"server":{...}}
//   - POST /messages?name=&ack= (body: the message text, at most 64 KiB) -> {"seq":S,"unread":N}
//   - GET  /messages?name=&ack=          -> {"messages":[{"seq","from","at","text"}],"unread":N}
//   - GET  /wait?name=&ack=&timeout=     -> as GET /messages, after blocking while nothing is unread
//   - GET  /history?after=               -> as GET /messages, every sender's messages above after;
//     it joins nobody, moves no position and is not activity for the quiet timeout
//   - POST /close                        -> {} (the board closes and the server stops)
//
// A messages reply carries the oldest unread messages up to 1 MiB encoded, at least one, and
// its "unread" counts those it left out. A join's key is the joining session's key (SessionKey):
// a name the board holds under another non-empty key is refused, and the ack applies before the
// count. Its reply names the serving process (Server), so a participant on the same machine can
// tell a board that has ended from one it cannot reach. A refusal is {"code","message"} with 400
// invalid, 409 full, participants or name_taken, 413 too_large or 410 closed.
//
// A handler reads the query, calls the Board and encodes its answer: no board rule lives here.
//
// A worktree's participant side keeps its join record, <git-dir>/capcom/board-join.json (mode
// 0600): the board's address, its server, the default name and, per name, the cursor (the highest
// sequence number received, sent as ack), the last-seen unread count and its time. A Session runs every
// participant call against that record.
//
// Files: doc.go (this map), routes.go (the wire types and the server side), client.go (the
// client side), server.go (the process that serves a board), record.go (the join record and the
// record paths), session.go (participant calls over the join record).
//
// Layering: boardlink imports internal/board, internal/websrv, internal/nodefile, internal/proc
// and the standard library; never internal/ui.
package boardlink
