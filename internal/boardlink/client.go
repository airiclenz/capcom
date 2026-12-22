package boardlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/airiclenz/capcom/internal/websrv"
)

// waitGrace is how much longer than its timeout a Wait gives the server to answer before it
// counts the board as not reachable.
const waitGrace = 15 * time.Second

// callTimeout bounds every call that does not wait on the board: long enough for a full reply of
// 1 MiB over a slow tunnel, and short enough that a board that accepts but never answers, as a
// frozen one does, is reported before an agent program stops the command.
const callTimeout = 30 * time.Second

// Errors a Client call returns, wrapped with the host and port; test them with errors.Is. A
// refusal is a *RefusalError instead.
var (
	// ErrGone is a board that has ended: it answered that it is closed (410), or a Session found
	// that the process that served it on this machine is gone.
	ErrGone = errors.New("board is gone")
	// ErrUnreachable is a board that did not answer, so it has ended or the connection to it is
	// down: nothing answered at the address (the error also wraps websrv.ErrGone), or no whole
	// reply came in time: 30 seconds, for a Wait its timeout plus 15 seconds, or the ctx's own
	// deadline.
	ErrUnreachable = errors.New("board is not reachable")
	// ErrToken is a server that refused the address's token (401).
	ErrToken = errors.New("token refused")
)

// RefusalError is a board's refusal of one call: Code is CodeInvalid, CodeFull,
// CodeParticipants, CodeNameTaken or CodeTooLarge, and Message is the board's own text, which never carries
// the token.
type RefusalError struct {
	HostPort string
	Code     string
	Message  string
}

// Error names the board's host and port, the code and the board's message.
func (e *RefusalError) Error() string {
	return fmt.Sprintf("boardlink: board at %s refused (%s): %s", e.HostPort, e.Code, e.Message)
}

// Client calls the board served at Address, the text of the server's Instance.URL,
// http://host:port/?t=<token>; the token travels in the Authorization header. The zero value
// with Address set is ready to use, and safe for concurrent use. No error names the token.
type Client struct {
	Address string

	// call sends one request; nil means websrv.Call. Tests set it to reach Routes in memory.
	call func(ctx context.Context, address string, request websrv.Request) (websrv.Response, error)
}

// Join puts name on the board under the session key key, moving name's read position to ack,
// and returns the participants and name's unread count. A name the board holds under another
// non-empty key is a *RefusalError with CodeNameTaken; an empty key on either side resumes.
func (c *Client) Join(ctx context.Context, name, key string, ack uint64) (JoinReply, error) {
	var reply JoinReply
	query := readQuery(name, ack)
	query.Set(paramKey, key)
	request := websrv.Request{Method: methodPost, Path: pathJoin, Query: query}
	err := c.do(ctx, request, &reply)
	return reply, err
}

// Post posts text as a message from name, moving name's read position to ack, and returns the
// message's sequence number and name's unread count.
func (c *Client) Post(ctx context.Context, name, text string, ack uint64) (PostReply, error) {
	var reply PostReply
	request := websrv.Request{Method: methodPost, Path: pathMessages, Query: readQuery(name, ack), Body: []byte(text)}
	err := c.do(ctx, request, &reply)
	return reply, err
}

// Read moves name's read position to ack and returns the oldest messages unread for name, with
// the count of those the reply left out.
func (c *Client) Read(ctx context.Context, name string, ack uint64) (MessagesReply, error) {
	var reply MessagesReply
	request := websrv.Request{Method: methodGet, Path: pathMessages, Query: readQuery(name, ack)}
	err := c.do(ctx, request, &reply)
	return reply, err
}

// History returns the oldest messages above the sequence number after, from every sender, with
// the count of those the reply left out. It joins nobody, moves no read position and does not
// count as activity for the board's quiet timeout.
func (c *Client) History(ctx context.Context, after uint64) (MessagesReply, error) {
	var reply MessagesReply
	query := url.Values{paramAfter: {strconv.FormatUint(after, 10)}}
	request := websrv.Request{Method: methodGet, Path: pathHistory, Query: query}
	err := c.do(ctx, request, &reply)
	return reply, err
}

// Wait is Read that blocks on the board while nothing is unread for name, for at most timeout
// (the board clamps it to its quiet timeout); a reply with no messages is a timeout. No reply
// within timeout plus 15 seconds is ErrUnreachable.
func (c *Client) Wait(ctx context.Context, name string, ack uint64, timeout time.Duration) (MessagesReply, error) {
	query := readQuery(name, ack)
	query.Set(paramTimeout, timeout.String())
	request := websrv.Request{Method: methodGet, Path: pathWait, Query: query}

	var reply MessagesReply
	err := c.doWithin(ctx, timeout+waitGrace, request, &reply)
	return reply, err
}

// Close closes the board, which stops its server.
func (c *Client) Close(ctx context.Context) error {
	var reply struct{}
	return c.do(ctx, websrv.Request{Method: methodPost, Path: pathClose}, &reply)
}

// readQuery is the name and ack parameters every join, read and post carries.
func readQuery(name string, ack uint64) url.Values {
	return url.Values{paramName: {name}, paramAck: {strconv.FormatUint(ack, 10)}}
}

// do is doWithin callTimeout.
func (c *Client) do(ctx context.Context, request websrv.Request, reply any) error {
	return c.doWithin(ctx, callTimeout, request, reply)
}

// doWithin sends request and decodes a 200 reply into reply; any other answer is the error it maps
// to, and no whole reply within limit, or by ctx's own deadline, is ErrUnreachable.
func (c *Client) doWithin(ctx context.Context, limit time.Duration, request websrv.Request, reply any) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	call := c.call
	if call == nil {
		call = websrv.Call
	}
	response, err := call(ctx, c.Address, request)
	if errors.Is(err, websrv.ErrGone) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("boardlink: %w: %w", ErrUnreachable, err)
	}
	if err != nil {
		return fmt.Errorf("boardlink: %w", err)
	}

	hostPort := c.hostPort()
	if response.Status != statusOK {
		return replyError(hostPort, response)
	}
	if err := json.Unmarshal(response.Body, reply); err != nil {
		return fmt.Errorf("boardlink: board at %s sent a malformed reply to %s %s: %w", hostPort, request.Method, request.Path, err)
	}
	return nil
}

// replyError maps an answer other than 200 to its error: 401, 410 and websrv's own 413 by
// status, the board's refusals by their code.
func replyError(hostPort string, response websrv.Response) error {
	if response.Status == statusUnauthorized {
		return fmt.Errorf("boardlink: board at %s: %w", hostPort, ErrToken)
	}
	var refused errorReply
	isRefusal := json.Unmarshal(response.Body, &refused) == nil && refused.Code != ""
	switch {
	case response.Status == statusGone || refused.Code == CodeClosed:
		return fmt.Errorf("boardlink: board at %s: %w: it is closed", hostPort, ErrGone)
	case isRefusal:
		return &RefusalError{HostPort: hostPort, Code: refused.Code, Message: refused.Message}
	case response.Status == statusTooLarge:
		return &RefusalError{HostPort: hostPort, Code: CodeTooLarge, Message: fmt.Sprintf("message over the %d-byte body cap", maxMessageBody)}
	default:
		return fmt.Errorf("boardlink: board at %s answered with unexpected status %d", hostPort, response.Status)
	}
}

// hostPort is the host and port of Address, for error messages; Call has already parsed it by
// the time a reply needs naming.
func (c *Client) hostPort() string {
	hostPort, _, err := websrv.ParseAddress(c.Address)
	if err != nil {
		return "the given address"
	}
	return hostPort
}
