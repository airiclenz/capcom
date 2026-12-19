package uiweb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/charmbracelet/colorprofile"

	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/ui"
)

// The close codes a session ends with (RFC 6455 section 7.4.1).
const (
	// closeNormal ends a session whose UI program ended.
	closeNormal = 1000
	// closePolicyViolation ends a session whose browser sent no size in time, or a text frame
	// that is not a size.
	closePolicyViolation = 1008
	// closeInternalError ends a session whose store or index could not be opened, or whose UI
	// program failed.
	closeInternalError = 1011
)

// firstSizeWait is how long a session waits for the browser's first size frame.
const firstSizeWait = 5 * time.Second

// The bounds of each side of a terminal size, in columns or rows.
const (
	minTerminalSide = 1
	maxTerminalSide = 1000
)

// webEnvironment is the terminal environment every web session's UI program runs with: xterm.js
// draws 256 colours and true colour.
var webEnvironment = []string{"TERM=xterm-256color", "COLORTERM=truecolor"}

// sessionConn is the websocket session one UI program runs on; *websrv.Conn satisfies it. Read
// returns the next whole message and whether it is text, and an error once the session has ended;
// Write sends one message; Close sends a close frame and ends the session, and does nothing on a
// session already closed. Read may run beside Write and Close.
type sessionConn interface {
	Read() (payload []byte, isText bool, err error)
	Write(payload []byte, isText bool) error
	Close(code int, reason string) error
}

// incoming is one message the browser sent.
type incoming struct {
	payload []byte
	isText  bool
}

// sizeFrame is the text frame a browser sends its terminal's size in, {"cols":N,"rows":M}.
// Both fields are pointers so a missing one is told apart from 0.
type sizeFrame struct {
	Cols *int `json:"cols"`
	Rows *int `json:"rows"`
}

// parseSize reads a size frame: one JSON object holding exactly cols and rows, each an integer
// from 1 to 1000. Anything else is an error saying what is wrong, fit for a close reason.
func parseSize(payload []byte) (ui.Size, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var frame sizeFrame
	if err := decoder.Decode(&frame); err != nil {
		return ui.Size{}, errors.New(`text frame is not {"cols":N,"rows":M}`)
	}
	if decoder.More() {
		return ui.Size{}, errors.New(`text frame holds more than {"cols":N,"rows":M}`)
	}
	if frame.Cols == nil || frame.Rows == nil {
		return ui.Size{}, errors.New(`text frame lacks cols or rows`)
	}
	cols, rows := *frame.Cols, *frame.Rows
	if cols < minTerminalSide || cols > maxTerminalSide || rows < minTerminalSide || rows > maxTerminalSide {
		return ui.Size{}, fmt.Errorf("terminal size %dx%d is outside %d to %d", cols, rows, minTerminalSide, maxTerminalSide)
	}
	return ui.Size{Width: cols, Height: rows}, nil
}

// frameWriter is a UI program's screen: each write goes to the browser as one binary frame, with
// every line feed turned into a carriage return and a line feed. Without a terminal as its input
// the program draws as if a terminal driver did that (the ONLCR mode of a tty): it moves down a row
// with a bare line feed and counts the cursor as back in the first column. xterm.js moves only
// down, so without this each such row would start where the row above ended.
type frameWriter struct {
	conn sessionConn
}

func (w frameWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := w.conn.Write(bytes.ReplaceAll(p, lineFeed, carriageReturnLineFeed), false); err != nil {
		return 0, err
	}
	return len(p), nil
}

// lineFeed and carriageReturnLineFeed are what frameWriter replaces and what it writes instead.
var (
	lineFeed               = []byte("\n")
	carriageReturnLineFeed = []byte("\r\n")
)

// runSession runs one UI program on conn for options, until the program ends, the browser leaves
// or ctx ends. It first waits up to sizeWait for the browser's first message, which must be a size
// frame; none in time, or any other first message, closes the session with 1008 and starts no
// program. It then opens a store and an index of its own, so no index is shared between
// sessions, and runs ui.Run at that size: read-only unless options.AllowWrites, never with the
// editor or the host clipboard, in true colour. Binary frames are the program's keys and its
// screen goes out as binary frames; each later size frame resizes it, and a text frame that is
// not a size closes the session with 1008 and stops the program. The program ending closes the
// session with 1000; a store, index or program failure closes it with 1011, the error as the
// reason. conn is closed and every goroutine runSession started has ended when it returns.
func runSession(ctx context.Context, conn sessionConn, options Options, sizeWait time.Duration) {
	// The reader ends once conn is closed or the session's ctx ends, the pump once the reader has;
	// every path out closes conn, and the deferred cancel runs before this wait.
	var workers sync.WaitGroup
	defer workers.Wait()
	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()
	messages := make(chan incoming)
	workers.Go(func() { readMessages(sessionCtx, conn, messages) })

	size, isSized := awaitFirstSize(sessionCtx, conn, messages, sizeWait)
	if !isSized {
		// Close does nothing on a session awaitFirstSize already closed.
		closeSession(conn, closeNormal, "")
		return
	}
	code, reason := runProgram(sessionCtx, conn, messages, &workers, options, size)
	cancelSession()
	closeSession(conn, code, reason)
}

// readMessages hands each message conn reads to messages until a Read fails or ctx ends, then
// closes messages.
func readMessages(ctx context.Context, conn sessionConn, messages chan<- incoming) {
	defer close(messages)
	for {
		payload, isText, err := conn.Read()
		if err != nil {
			return
		}
		select {
		case messages <- incoming{payload: payload, isText: isText}:
		case <-ctx.Done():
			return
		}
	}
}

// awaitFirstSize waits up to wait for the first message on messages and returns the size it
// carries. No message in time, or a first message that is not a size frame, closes conn with
// 1008 and returns false; so does the browser leaving or ctx ending, without a close of its own.
func awaitFirstSize(ctx context.Context, conn sessionConn, messages <-chan incoming, wait time.Duration) (ui.Size, bool) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ui.Size{}, false
	case <-timer.C:
		closeSession(conn, closePolicyViolation, fmt.Sprintf("no terminal size within %s", wait))
		return ui.Size{}, false
	case message, isOpen := <-messages:
		if !isOpen {
			return ui.Size{}, false
		}
		if !message.isText {
			closeSession(conn, closePolicyViolation, "the first frame is not the terminal size")
			return ui.Size{}, false
		}
		size, err := parseSize(message.payload)
		if err != nil {
			closeSession(conn, closePolicyViolation, err.Error())
			return ui.Size{}, false
		}
		return size, true
	}
}

// runProgram opens a store and an index of the session's own and runs ui.Run on conn at size
// until the program ends, feeding it the keys and sizes on messages. It returns the close code
// and reason the session ends with: 1000 when the program ended, 1011 with the error when the
// store, the index or the program failed. A text frame that is not a size closes conn with 1008
// at once and stops the program. The goroutine that feeds the program joins workers.
func runProgram(ctx context.Context, conn sessionConn, messages <-chan incoming, workers *sync.WaitGroup, options Options, size ui.Size) (int, string) {
	opened, err := store.Open(options.Dir)
	if err != nil {
		return closeInternalError, err.Error()
	}
	sessionIndex, err := index.Open(opened, index.ModeRefresh)
	if err != nil {
		return closeInternalError, err.Error()
	}

	programCtx, stopProgram := context.WithCancel(ctx)
	defer stopProgram()
	keysIn, keys := io.Pipe()
	resizes := make(chan ui.Size)
	workers.Go(func() { pumpMessages(programCtx, stopProgram, conn, messages, keys, resizes) })

	runErr := ui.Run(ui.Options{
		Store:              opened,
		Index:              sessionIndex,
		Tab:                options.Tab,
		ID:                 options.ID,
		IsTabGiven:         options.IsTabGiven,
		In:                 keysIn,
		Out:                frameWriter{conn: conn},
		NoColor:            options.NoColor,
		Version:            options.Version,
		Context:            programCtx,
		Width:              size.Width,
		Height:             size.Height,
		Resizes:            resizes,
		ColorProfile:       colorprofile.TrueColor,
		Environment:        webEnvironment,
		IsReadOnly:         !options.AllowWrites,
		IsEditorOff:        true,
		IsHostClipboardOff: true,
	})
	stopProgram()
	// Closing the read end makes a key still being handed over fail at once, so the pump ends.
	_ = keysIn.Close() // An io.Pipe's Close never fails.
	if closeErr := sessionIndex.Close(); closeErr != nil {
		runErr = errors.Join(runErr, fmt.Errorf("close the index %s: %w", index.Path(opened), closeErr))
	}
	if runErr != nil {
		return closeInternalError, runErr.Error()
	}
	return closeNormal, ""
}

// pumpMessages feeds the program the messages after the first: a binary frame's bytes go to keys,
// a size frame to resizes. A text frame that is not a size closes conn with 1008 and calls stop.
// It calls stop when messages is closed, as the browser has left, and returns then; once ctx ends
// it drops what arrives until messages is closed.
func pumpMessages(ctx context.Context, stop context.CancelFunc, conn sessionConn, messages <-chan incoming, keys *io.PipeWriter, resizes chan<- ui.Size) {
	defer stop()
	// The program reads no more keys once it ended; the pipe's read end is then closed.
	defer func() { _ = keys.Close() }()
	for message := range messages {
		if ctx.Err() != nil {
			continue
		}
		if !message.isText {
			// A write fails only once the program has ended, which ctx reports next.
			_, _ = keys.Write(message.payload)
			continue
		}
		size, err := parseSize(message.payload)
		if err != nil {
			closeSession(conn, closePolicyViolation, err.Error())
			stop()
			continue
		}
		select {
		case resizes <- size:
		case <-ctx.Done():
		}
	}
}

// closeSession closes conn with code and reason. A close that fails means the browser is already
// gone, and the session ends either way.
func closeSession(conn sessionConn, code int, reason string) {
	_ = conn.Close(code, reason)
}
