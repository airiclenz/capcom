package board

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"
)

// maxNameBytes is the longest participant name, in bytes.
const maxNameBytes = 64

// Errors a Board call returns, wrapped with the detail of the refusal; test them with
// errors.Is. A refused call changes nothing.
var (
	// ErrInvalid refuses a name that is not 1 to 64 bytes of [A-Za-z0-9._-], or a message
	// text that is empty or not UTF-8.
	ErrInvalid = errors.New("invalid input")
	// ErrTooLarge refuses a message text over Limits.MaxMessageBytes.
	ErrTooLarge = errors.New("message too large")
	// ErrFull refuses a post once the Board holds Limits.MaxMessages messages.
	ErrFull = errors.New("board full")
	// ErrTooManyParticipants refuses a new name once Limits.MaxParticipants names are on the
	// Board.
	ErrTooManyParticipants = errors.New("too many participants")
	// ErrNameTaken refuses a keyed Join under a name the Board holds under another non-empty
	// session key: another session is using that name.
	ErrNameTaken = errors.New("name taken")
	// ErrClosed is every call's answer once Close has run.
	ErrClosed = errors.New("board closed")
)

// Limits are a Board's caps. Each one refuses the call that would pass it; none trims.
type Limits struct {
	// MaxMessageBytes is the largest message text, in bytes.
	MaxMessageBytes int
	// MaxMessages is the most messages a Board holds over its life.
	MaxMessages int
	// MaxParticipants is the most names a Board admits over its life.
	MaxParticipants int
}

// DefaultLimits are ADR 0026's caps: 64 KiB per message, 1000 messages and 16 participants.
var DefaultLimits = Limits{
	MaxMessageBytes: 64 << 10,
	MaxMessages:     1000,
	MaxParticipants: 16,
}

// Clock is the time source a Board reads: Now stamps a message and NewTimer bounds a Wait.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// Timer is the one-shot timer a Clock makes: C fires once after its duration, Stop releases it.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// SystemClock is the Clock of the time package.
var SystemClock Clock = systemClock{}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) NewTimer(d time.Duration) Timer { return systemTimer{time.NewTimer(d)} }

type systemTimer struct{ timer *time.Timer }

func (t systemTimer) C() <-chan time.Time { return t.timer.C }

func (t systemTimer) Stop() bool { return t.timer.Stop() }

// Message is one accepted post. Seq starts at 1 and grows by one per accepted post, so it is
// also the message's index plus one.
type Message struct {
	Seq  uint64
	From string
	At   time.Time
	Text string
}

// Board is one board's messages, participants and read positions behind one mutex. It is safe
// for concurrent use and runs no goroutine of its own. Build it with New.
type Board struct {
	limits Limits
	clock  Clock

	mu        sync.Mutex
	messages  []Message
	names     []string          // participants in join order
	positions map[string]uint64 // the last sequence each participant acked
	keys      map[string]string // the session key of each name's first keyed Join
	notify    chan struct{}     // closed and replaced on every post, closed for good by Close
	closed    bool
}

// New returns an empty, open Board with the given caps, reading time from clock (SystemClock
// outside tests; it must not be nil).
func New(limits Limits, clock Clock) *Board {
	return &Board{
		limits:    limits,
		clock:     clock,
		positions: make(map[string]uint64),
		keys:      make(map[string]string),
		notify:    make(chan struct{}),
	}
}

// Join puts name on the Board under the session key key and returns the names on it in join
// order. A new name takes a slot at read position 0 and stores key. A name already on the
// Board resumes with its position kept when its stored key is empty, key is empty, or the two
// match; a name with no stored key, such as one an implicit join by Post, Unread or Wait put on
// the Board, adopts a non-empty key. It returns ErrInvalid for a bad name,
// ErrTooManyParticipants for a new name past the cap, ErrNameTaken when name is held under
// another non-empty key and ErrClosed after Close.
func (b *Board) Join(name, key string) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.admitLocked(name); err != nil {
		return nil, err
	}
	if held := b.keys[name]; held != "" && key != "" && held != key {
		return nil, fmt.Errorf("%w: %q is held by another session", ErrNameTaken, name)
	}
	b.joinLocked(name)
	if key != "" && b.keys[name] == "" {
		b.keys[name] = key
	}
	return append([]string(nil), b.names...), nil
}

// Post appends text as a message from name, joining name first when it is not on the Board,
// and applies ack to name's read position. It returns the message's sequence number and the
// count of messages unread for name. It returns ErrTooLarge over the byte cap, ErrInvalid for
// a bad name or an empty or non-UTF-8 text, ErrFull once the message cap is reached,
// ErrTooManyParticipants for a new name past the cap and ErrClosed after Close; a refused post
// changes nothing, its ack included.
func (b *Board) Post(name, text string, ack uint64) (uint64, int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.admitLocked(name); err != nil {
		return 0, 0, err
	}
	if err := b.checkTextLocked(text); err != nil {
		return 0, 0, err
	}

	b.joinLocked(name)
	b.ackLocked(name, ack)
	seq := uint64(len(b.messages)) + 1
	b.messages = append(b.messages, Message{Seq: seq, From: name, At: b.clock.Now(), Text: text})
	close(b.notify)
	b.notify = make(chan struct{})
	return seq, len(b.unseenLocked(name)), nil
}

// Unread applies ack to name's read position, joining name first when it is not on the
// Board, and returns the messages above that position posted by anyone but name, oldest
// first. It refuses as Join does.
func (b *Board) Unread(name string, ack uint64) ([]Message, error) {
	unread, _, err := b.poll(name, ack)
	return unread, err
}

// Wait is Unread that blocks while nothing is unread: it returns the unread messages at once
// when there are any, else waits until another participant posts, timeout passes (no
// messages and a nil error), ctx ends (its error) or Close runs (ErrClosed). A timeout of zero
// or less never blocks. It refuses as Join does.
func (b *Board) Wait(ctx context.Context, name string, ack uint64, timeout time.Duration) ([]Message, error) {
	unread, notify, err := b.poll(name, ack)
	if err != nil || len(unread) > 0 || timeout <= 0 {
		return unread, err
	}

	timer := b.clock.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-notify:
		case <-timer.C():
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		// A post by name itself wakes the wait too but leaves nothing unread: wait on.
		unread, notify, err = b.poll(name, ack)
		if err != nil || len(unread) > 0 {
			return unread, err
		}
	}
}

// History returns every message above the sequence number after, from every sender, oldest
// first: none when after is the last sequence or past it. It joins nobody and moves no read
// position. It returns ErrClosed after Close.
func (b *Board) History(after uint64) ([]Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return nil, ErrClosed
	}
	from := min(after, uint64(len(b.messages)))
	return append([]Message(nil), b.messages[from:]...), nil
}

// Close ends the Board: a blocked Wait returns ErrClosed, and so does every later call.
// Closing a closed Board does nothing.
func (b *Board) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}
	b.closed = true
	close(b.notify)
}

// poll joins name if needed, applies ack and returns name's unread messages with the notify
// channel the next post closes.
func (b *Board) poll(name string, ack uint64) ([]Message, <-chan struct{}, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.admitLocked(name); err != nil {
		return nil, nil, err
	}
	b.joinLocked(name)
	b.ackLocked(name, ack)
	return b.unseenLocked(name), b.notify, nil
}

// admitLocked refuses a call under name when the Board is closed, name is bad, or name is new
// and the participant cap is reached.
func (b *Board) admitLocked(name string) error {
	if b.closed {
		return ErrClosed
	}
	if err := checkName(name); err != nil {
		return err
	}
	if _, known := b.positions[name]; !known && len(b.names) >= b.limits.MaxParticipants {
		return fmt.Errorf("%w: %q cannot join, the board holds its %d participants",
			ErrTooManyParticipants, name, b.limits.MaxParticipants)
	}
	return nil
}

// checkTextLocked refuses a message text over the byte cap, empty, not UTF-8, or past the
// message cap.
func (b *Board) checkTextLocked(text string) error {
	if len(text) > b.limits.MaxMessageBytes {
		return fmt.Errorf("%w: %d bytes, at most %d", ErrTooLarge, len(text), b.limits.MaxMessageBytes)
	}
	if text == "" {
		return fmt.Errorf("%w: the message is empty", ErrInvalid)
	}
	if !utf8.ValidString(text) {
		return fmt.Errorf("%w: the message is not UTF-8", ErrInvalid)
	}
	if len(b.messages) >= b.limits.MaxMessages {
		return fmt.Errorf("%w: the board holds its %d messages", ErrFull, b.limits.MaxMessages)
	}
	return nil
}

// joinLocked adds name at position 0 unless it is on the Board; admitLocked has passed it.
func (b *Board) joinLocked(name string) {
	if _, known := b.positions[name]; known {
		return
	}
	b.names = append(b.names, name)
	b.positions[name] = 0
}

// ackLocked moves name's position to max(position, min(ack, last sequence)).
func (b *Board) ackLocked(name string, ack uint64) {
	last := uint64(len(b.messages))
	b.positions[name] = max(b.positions[name], min(ack, last))
}

// unseenLocked returns the messages above name's position that name did not post, oldest
// first.
func (b *Board) unseenLocked(name string) []Message {
	var unread []Message
	for _, m := range b.messages[b.positions[name]:] {
		if m.From != name {
			unread = append(unread, m)
		}
	}
	return unread
}

// checkName refuses a name that is not 1 to 64 bytes of [A-Za-z0-9._-].
func checkName(name string) error {
	if name == "" || len(name) > maxNameBytes {
		return fmt.Errorf("%w: name %q is not 1 to %d bytes", ErrInvalid, name, maxNameBytes)
	}
	for i := 0; i < len(name); i++ {
		if !isNameByte(name[i]) {
			return fmt.Errorf("%w: name %q has a byte outside [A-Za-z0-9._-]", ErrInvalid, name)
		}
	}
	return nil
}

// isNameByte reports whether c may appear in a participant name.
func isNameByte(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	default:
		return c == '.' || c == '_' || c == '-'
	}
}
