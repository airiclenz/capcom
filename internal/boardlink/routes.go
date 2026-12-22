package boardlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/airiclenz/capcom/internal/board"
	"github.com/airiclenz/capcom/internal/websrv"
)

// The paths of the board's routes.
const (
	pathJoin     = "/join"
	pathMessages = "/messages"
	pathWait     = "/wait"
	pathHistory  = "/history"
	pathClose    = "/close"
)

// The methods the routes answer.
const (
	methodGet  = "GET"
	methodPost = "POST"
)

// The query parameters the routes read.
const (
	paramName    = "name"
	paramKey     = "key"
	paramAck     = "ack"
	paramTimeout = "timeout"
	paramAfter   = "after"
)

// The HTTP statuses the routes answer with and the client reads.
const (
	statusOK           = 200
	statusInvalid      = 400
	statusUnauthorized = 401
	statusGone         = 410
	statusConflict     = 409
	statusTooLarge     = 413
	statusInternal     = 500
)

// The codes a refusal carries in its {"code","message"} body.
const (
	// CodeInvalid refuses a bad name, an empty or non-UTF-8 text, or a malformed parameter.
	CodeInvalid = "invalid"
	// CodeFull refuses a post once the board holds its message cap.
	CodeFull = "full"
	// CodeParticipants refuses a new name once the board holds its participant cap.
	CodeParticipants = "participants"
	// CodeNameTaken refuses a keyed join under a name the board holds under another session key.
	CodeNameTaken = "name_taken"
	// CodeTooLarge refuses a message over the per-message cap or the route's body cap.
	CodeTooLarge = "too_large"
	// CodeClosed answers every call once the board has closed or its server is stopping.
	CodeClosed = "closed"
)

// jsonContentType is the Content-Type of every reply the routes encode.
const jsonContentType = "application/json"

// maxMessageBody is POST /messages' body cap, ADR 0026's 64 KiB per message.
const maxMessageBody = 64 << 10

// maxReplyMessages bounds the encoded messages one messages reply carries; the first unread
// message goes in whatever its size, so a reply always moves a reader forward.
const maxReplyMessages = 1 << 20

// Message is one board message as the wire carries it.
type Message struct {
	Seq  uint64    `json:"seq"`
	From string    `json:"from"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// JoinReply is POST /join's answer: the names on the board in join order, the count of messages
// unread for the joining name and the process that serves the board, left out when unknown.
type JoinReply struct {
	Participants []string `json:"participants"`
	Unread       int      `json:"unread"`
	Server       Server   `json:"server,omitzero"`
}

// PostReply is POST /messages' answer: the new message's sequence number and the count of
// messages unread for the poster.
type PostReply struct {
	Seq    uint64 `json:"seq"`
	Unread int    `json:"unread"`
}

// MessagesReply is the answer of GET /messages, GET /wait and GET /history: the oldest unread
// messages (for a history, the oldest above its after), and the count of those the reply left
// out. Messages is empty after a wait that timed out.
type MessagesReply struct {
	Messages []Message `json:"messages"`
	Unread   int       `json:"unread"`
}

// errorReply is the body of every refusal.
type errorReply struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Routes serves b as the board's websrv routes, in the calling process, which a join reply names
// as the board's server. A wait's timeout is clamped to idle, the
// server's quiet timeout, and blocks on the handler's ctx; GET /history is a quiet route, so a
// view that only follows the board does not keep it open; POST /close closes b, calls stop
// (which must end the server, as cancelling Serve's ctx does) and still answers 200.
func Routes(b *board.Board, idle time.Duration, stop func()) []websrv.Route {
	server := thisServer()
	return []websrv.Route{
		{Method: methodPost, Path: pathJoin, Handle: func(_ context.Context, request *websrv.Request) websrv.Response {
			return handleJoin(b, server, request)
		}},
		{Method: methodPost, Path: pathMessages, MaxBody: maxMessageBody, Handle: func(_ context.Context, request *websrv.Request) websrv.Response {
			return handlePost(b, request)
		}},
		{Method: methodGet, Path: pathMessages, Handle: func(_ context.Context, request *websrv.Request) websrv.Response {
			return handleRead(b, request)
		}},
		{Method: methodGet, Path: pathWait, Handle: func(ctx context.Context, request *websrv.Request) websrv.Response {
			return handleWait(ctx, b, idle, request)
		}},
		{Method: methodGet, Path: pathHistory, IsQuiet: true, Handle: func(_ context.Context, request *websrv.Request) websrv.Response {
			return handleHistory(b, request)
		}},
		{Method: methodPost, Path: pathClose, Handle: func(context.Context, *websrv.Request) websrv.Response {
			b.Close()
			stop()
			return encodeReply(struct{}{})
		}},
	}
}

// handleJoin joins the query's name under its session key, applies its ack and answers with the
// participants, the name's unread count and server. A refused join applies no ack.
func handleJoin(b *board.Board, server Server, request *websrv.Request) websrv.Response {
	ack, err := parseAck(request.Query)
	if err != nil {
		return refusal(err)
	}
	name := request.Query.Get(paramName)
	participants, err := b.Join(name, request.Query.Get(paramKey))
	if err != nil {
		return refusal(err)
	}
	// The ack is what the joining worktree already received, so the count matches the next read.
	unread, err := b.Unread(name, ack)
	if err != nil {
		return refusal(err)
	}
	return encodeReply(JoinReply{Participants: participants, Unread: len(unread), Server: server})
}

// handlePost posts the body as a message from the query's name, applying its ack.
func handlePost(b *board.Board, request *websrv.Request) websrv.Response {
	ack, err := parseAck(request.Query)
	if err != nil {
		return refusal(err)
	}
	seq, unread, err := b.Post(request.Query.Get(paramName), string(request.Body), ack)
	if err != nil {
		return refusal(err)
	}
	return encodeReply(PostReply{Seq: seq, Unread: unread})
}

// handleRead answers with the messages unread for the query's name, applying its ack.
func handleRead(b *board.Board, request *websrv.Request) websrv.Response {
	ack, err := parseAck(request.Query)
	if err != nil {
		return refusal(err)
	}
	unread, err := b.Unread(request.Query.Get(paramName), ack)
	if err != nil {
		return refusal(err)
	}
	return encodeReply(fitReply(unread))
}

// handleWait is handleRead that blocks in Board.Wait for at most the query's timeout, clamped
// to idle; a ctx that ends first, as on a server stop, is answered as a closed board.
func handleWait(ctx context.Context, b *board.Board, idle time.Duration, request *websrv.Request) websrv.Response {
	ack, err := parseAck(request.Query)
	if err != nil {
		return refusal(err)
	}
	timeout, err := parseTimeout(request.Query)
	if err != nil {
		return refusal(err)
	}
	unread, err := b.Wait(ctx, request.Query.Get(paramName), ack, min(timeout, idle))
	if err != nil {
		return refusal(err)
	}
	return encodeReply(fitReply(unread))
}

// handleHistory answers with the messages above the query's after from every sender, joining
// nobody and moving no read position.
func handleHistory(b *board.Board, request *websrv.Request) websrv.Response {
	after, err := parseSeq(request.Query, paramAfter)
	if err != nil {
		return refusal(err)
	}
	history, err := b.History(after)
	if err != nil {
		return refusal(err)
	}
	return encodeReply(fitReply(history))
}

// parseAck reads the ack parameter, a decimal sequence number; absent means 0. A malformed one
// is an error wrapping board.ErrInvalid.
func parseAck(query url.Values) (uint64, error) {
	return parseSeq(query, paramAck)
}

// parseSeq reads the parameter param, a decimal sequence number; absent means 0. A malformed one
// is an error wrapping board.ErrInvalid.
func parseSeq(query url.Values, param string) (uint64, error) {
	text := query.Get(param)
	if text == "" {
		return 0, nil
	}
	seq, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: %s %q is not a sequence number", board.ErrInvalid, param, text)
	}
	return seq, nil
}

// parseTimeout reads the timeout parameter, a Go duration such as "10m0s" that is not negative.
// An absent, malformed or negative one is an error wrapping board.ErrInvalid.
func parseTimeout(query url.Values) (time.Duration, error) {
	timeout, err := time.ParseDuration(query.Get(paramTimeout))
	if err != nil || timeout < 0 {
		return 0, fmt.Errorf("%w: timeout %q is not a duration of 0 or more", board.ErrInvalid, query.Get(paramTimeout))
	}
	return timeout, nil
}

// fitReply puts the oldest of unread into a reply, as many as fit in maxReplyMessages encoded
// and at least one, and counts the rest as unread. A history passes its messages as unread.
func fitReply(unread []board.Message) MessagesReply {
	reply := MessagesReply{Messages: make([]Message, 0, len(unread))}
	size := 0
	for _, message := range unread {
		wire := Message{Seq: message.Seq, From: message.From, At: message.At, Text: message.Text}
		encoded, err := json.Marshal(wire)
		// The comma that separates it from the one before counts too.
		size += len(encoded) + 1
		if len(reply.Messages) > 0 && (err != nil || size > maxReplyMessages) {
			break
		}
		reply.Messages = append(reply.Messages, wire)
	}
	reply.Unread = len(unread) - len(reply.Messages)
	return reply
}

// refusal answers a board error with its status and code, and its text as the message.
func refusal(err error) websrv.Response {
	status, code := statusInvalid, CodeInvalid
	switch {
	case errors.Is(err, board.ErrFull):
		status, code = statusConflict, CodeFull
	case errors.Is(err, board.ErrTooManyParticipants):
		status, code = statusConflict, CodeParticipants
	case errors.Is(err, board.ErrNameTaken):
		status, code = statusConflict, CodeNameTaken
	case errors.Is(err, board.ErrTooLarge):
		status, code = statusTooLarge, CodeTooLarge
	case errors.Is(err, board.ErrClosed), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status, code = statusGone, CodeClosed
	}
	return encode(status, errorReply{Code: code, Message: err.Error()})
}

// encodeReply answers 200 with value as JSON.
func encodeReply(value any) websrv.Response {
	return encode(statusOK, value)
}

// encode answers status with value as JSON. The wire types always encode; should one fail, the
// answer is a bare 500, which the client reports as an unexpected reply.
func encode(status int, value any) websrv.Response {
	body, err := json.Marshal(value)
	if err != nil {
		return websrv.Response{Status: statusInternal}
	}
	return websrv.Response{Status: status, ContentType: jsonContentType, Body: body}
}
