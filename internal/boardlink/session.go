package boardlink

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/websrv"
)

// ErrNotJoined is a participant call in a worktree with no join record: join a board first.
var ErrNotJoined = errors.New("not joined to a board")

// sessionKeyDigits is how many hex digits of the SHA-256 a session key and a machine key keep.
const sessionKeyDigits = 16

// SessionKey returns the session key a worktree joins under: the first 16 hex digits of the
// SHA-256 over the hostname, a NUL and the absolute worktree root, or over the root alone when
// the hostname is unreadable. It is the same on every call for one root on one machine and is
// never stored: the join record does not hold it.
func SessionKey(worktreeRoot string) string {
	root := worktreeRoot
	if absolute, err := filepath.Abs(worktreeRoot); err == nil {
		root = absolute
	}
	material := root
	// An unreadable hostname leaves a key that is still stable for this root.
	if hostname, err := os.Hostname(); err == nil {
		material = hostname + "\x00" + root
	}
	return shortHash(material)
}

// Session runs a worktree's participant calls against its join record at RecordPath: it sends
// each name's cursor as ack, stores what the reply says, and removes the record once the board
// is gone (ErrGone). A board that does not answer is gone too when the record names a server on
// this machine whose process has ended; otherwise the connection may only be down, so the call
// returns ErrUnreachable and the record stays for the next one. A name "" is the record's default name; a name not yet in the record starts at
// cursor 0, and the board joins it implicitly. Every call makes at most one request and never
// loops over replies, so a reply lost on the way leaves the cursor where it was and the next
// call receives the same messages again.
//
// Each stored update re-reads the record first and changes only the one name's entry, so calls
// from several processes of one worktree do not undo each other; an update whose record was
// meanwhile removed or replaced by another board's is dropped. Use NewSession; a Session is not
// safe for concurrent use.
type Session struct {
	RecordPath string

	// now reads the time stored as a name's seen time.
	now func() time.Time
	// call sends one request; nil means websrv.Call. Tests set it to reach Routes in memory.
	call func(ctx context.Context, address string, request websrv.Request) (websrv.Response, error)
}

// NewSession returns a Session over the join record at recordPath, on the system clock.
func NewSession(recordPath string) *Session {
	return &Session{RecordPath: recordPath, now: time.Now}
}

// Join puts name on the board at address under the session key key and writes the join record
// with name as its default, name's unread count and the board's server from the reply and the time
// now. A record for
// the same address keeps every name's cursor and sends name's as ack, so joining again resumes
// and the unread count matches the next read; any other record, an unreadable one included, is
// replaced and the ack is 0. A name the board holds under another key is a *RefusalError with
// CodeNameTaken and leaves the record as it is. A board that is gone removes a record naming
// address and returns ErrGone.
func (s *Session) Join(ctx context.Context, address, name, key string) (JoinReply, error) {
	reply, err := s.client(address).Join(ctx, name, key, s.joinAck(address, name))
	if err != nil {
		return JoinReply{}, s.settle(address, err)
	}
	return reply, s.save(address, name, &reply.Server, s.seen(0, reply.Unread))
}

// Record writes the join record for name on the board at address without a network call, as
// Join does with unread 0, seen now and the calling process as the board's server: `board open`
// records its host this way when its server announces, before the first request arrives.
func (s *Session) Record(address, name string) error {
	if address == "" || name == "" {
		return fmt.Errorf("boardlink: record a board in %s: the address and the name are required", s.RecordPath)
	}
	server := thisServer()
	return s.save(address, name, &server, s.seen(0, 0))
}

// Post posts text from name, sending name's cursor as ack, and stores the reply's unread count
// and now for name. The reply is returned even when storing it fails.
func (s *Session) Post(ctx context.Context, name, text string) (PostReply, error) {
	record, name, err := s.load(name)
	if err != nil {
		return PostReply{}, err
	}
	reply, err := s.client(record.Address).Post(ctx, name, text, record.Names[name].Cursor)
	if err != nil {
		return PostReply{}, s.settle(record.Address, err)
	}
	return reply, s.save(record.Address, name, nil, s.seen(0, reply.Unread))
}

// Read sends one read for name with its cursor as ack, then stores the highest sequence number
// received as name's cursor, with the reply's unread count (the messages it left out, for the
// next call) and now. The reply is returned even when storing it fails.
func (s *Session) Read(ctx context.Context, name string) (MessagesReply, error) {
	return s.receive(name, func(client *Client, name string, ack uint64) (MessagesReply, error) {
		return client.Read(ctx, name, ack)
	})
}

// Wait is Read that blocks on the board while nothing is unread for name, for at most timeout;
// a reply with no messages is a timeout and leaves the cursor where it was.
func (s *Session) Wait(ctx context.Context, name string, timeout time.Duration) (MessagesReply, error) {
	return s.receive(name, func(client *Client, name string, ack uint64) (MessagesReply, error) {
		return client.Wait(ctx, name, ack, timeout)
	})
}

// History returns the oldest messages above the sequence number after on the join record's board,
// from every sender, with the count of those the reply left out. It stores nothing: no name's
// cursor, unread count or seen time changes. A board that is gone removes the record and
// returns ErrGone.
func (s *Session) History(ctx context.Context, after uint64) (MessagesReply, error) {
	record, _, err := s.load("")
	if err != nil {
		return MessagesReply{}, err
	}
	reply, err := s.client(record.Address).History(ctx, after)
	if err != nil {
		return MessagesReply{}, s.settle(record.Address, err)
	}
	return reply, nil
}

// Leave removes the join record, with no network call; the board keeps the names on it.
func (s *Session) Leave() error {
	err := nodefile.RemoveFile(s.RecordPath)
	if errors.Is(err, fs.ErrNotExist) {
		return s.notJoined()
	}
	if err != nil {
		return fmt.Errorf("boardlink: remove join record: %w", err) // names the path
	}
	return nil
}

// Close closes the board of the join record, which stops its server, then removes the record.
func (s *Session) Close(ctx context.Context) error {
	record, found, err := ReadRecord(s.RecordPath)
	if err != nil {
		return err
	}
	if !found {
		return s.notJoined()
	}
	if err := s.client(record.Address).Close(ctx); err != nil {
		return s.settle(record.Address, err)
	}
	return s.removeIfFor(record.Address)
}

// receive runs one read-shaped call for name and stores its outcome.
func (s *Session) receive(
	name string,
	call func(client *Client, name string, ack uint64) (MessagesReply, error),
) (MessagesReply, error) {
	record, name, err := s.load(name)
	if err != nil {
		return MessagesReply{}, err
	}
	reply, err := call(s.client(record.Address), name, record.Names[name].Cursor)
	if err != nil {
		return MessagesReply{}, s.settle(record.Address, err)
	}

	var highest uint64
	for _, message := range reply.Messages {
		highest = max(highest, message.Seq)
	}
	return reply, s.save(record.Address, name, nil, s.seen(highest, reply.Unread))
}

// joinAck is name's cursor in a join record for address, the ack a join there sends; 0 when
// there is no such record or it does not read, as the join then replaces it.
func (s *Session) joinAck(address, name string) uint64 {
	record, found, err := ReadRecord(s.RecordPath)
	if err != nil || !found || record.Address != address {
		return 0
	}
	return record.Names[name].Cursor
}

// load reads the join record for a participant call and resolves name, "" to the default.
func (s *Session) load(name string) (Record, string, error) {
	record, found, err := ReadRecord(s.RecordPath)
	if err != nil {
		return Record{}, "", err
	}
	if !found {
		return Record{}, "", s.notJoined()
	}
	if name == "" {
		name = record.Name
	}
	return record, name, nil
}

// seen returns the update a reply makes to a name's state: the cursor moves up to received,
// never down, and the unread count and the seen time are replaced.
func (s *Session) seen(received uint64, unread int) func(NameState) NameState {
	now := s.now()
	return func(state NameState) NameState {
		state.Cursor = max(state.Cursor, received)
		state.Unread = unread
		state.Seen = now
		return state
	}
}

// save re-reads the join record and applies update to name's entry. With joined, the server of the
// board name just joined, name becomes the default, the record names that server and a record for
// another address, or none, is replaced by a fresh one for address; with nil a record no longer for
// address is left as it is and the update dropped.
func (s *Session) save(address, name string, joined *Server, update func(NameState) NameState) error {
	isJoining := joined != nil
	record, found, err := ReadRecord(s.RecordPath)
	if err != nil && !isJoining {
		return err
	}
	if !found || record.Address != address {
		if !isJoining {
			return nil
		}
		record = Record{Address: address}
	}
	if record.Names == nil {
		record.Names = map[string]NameState{}
	}
	if isJoining {
		record.Name = name
		record.Server = *joined
	}
	record.Names[name] = update(record.Names[name])
	return writeRecord(s.RecordPath, record)
}

// settle decides what the failed call err leaves of a join record for address, and returns the
// error to report. An ErrUnreachable board whose recorded server has ended is ErrGone, and a gone
// board's record is removed; after any other error the record stays.
func (s *Session) settle(address string, err error) error {
	if errors.Is(err, ErrUnreachable) && s.hasServerEnded(address) {
		err = fmt.Errorf("boardlink: board at %s: %w: its process has ended", s.client(address).hostPort(), ErrGone)
	}
	if !errors.Is(err, ErrGone) {
		return err
	}
	if removeErr := s.removeIfFor(address); removeErr != nil {
		return errors.Join(err, removeErr)
	}
	return err
}

// hasServerEnded reports whether the join record is for address and names a server that has ended.
func (s *Session) hasServerEnded(address string) bool {
	record, found, err := ReadRecord(s.RecordPath)
	return err == nil && found && record.Address == address && record.Server.HasEnded()
}

// removeIfFor removes the join record when it is still for address; an unreadable record stays.
func (s *Session) removeIfFor(address string) error {
	record, found, err := ReadRecord(s.RecordPath)
	if err != nil || !found || record.Address != address {
		return nil
	}
	return removeRecord(s.RecordPath)
}

// client returns the Client for the board at address, over the Session's call.
func (s *Session) client(address string) *Client {
	return &Client{Address: address, call: s.call}
}

// notJoined is ErrNotJoined naming the join record's path.
func (s *Session) notJoined() error {
	return fmt.Errorf("boardlink: %w: no join record at %s", ErrNotJoined, s.RecordPath)
}
