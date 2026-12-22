package boardlink

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// File names of a worktree's board records, in its `<git-dir>/capcom` directory.
const (
	joinRecordName   = "board-join.json"
	hostedRecordName = "board.json"
)

// recordMode is the permission of the join record: it holds the board's token.
const recordMode fs.FileMode = 0o600

// JoinRecordPath returns where the join record of the worktree whose `<git-dir>/capcom`
// directory is dir lives: dir/board-join.json.
func JoinRecordPath(dir string) string {
	return filepath.Join(dir, joinRecordName)
}

// HostedRecordPath returns where the live board a worktree hosts is recorded: dir/board.json,
// the websrv server record of its `board open` process.
func HostedRecordPath(dir string) string {
	return filepath.Join(dir, hostedRecordName)
}

// Record is a worktree's join record: the board it joined, the name post, read and wait use by
// default, and what each name used last saw there.
type Record struct {
	// Address is the board's address, the text of its server's Instance.URL; it holds the token.
	Address string `json:"address"`
	// Name is the default name: the one the last join or Session.Record used.
	Name string `json:"name"`
	// Names holds, per name used on the board, its cursor and last-seen unread count.
	Names map[string]NameState `json:"names"`
	// Server is the process that serves the board, as its join reply named it; zero when unknown.
	Server Server `json:"server,omitzero"`
}

// NameState is what one name last saw on the board.
type NameState struct {
	// Cursor is the highest sequence number the name received; read and wait send it as ack.
	Cursor uint64 `json:"cursor"`
	// Unread is the count of messages unread for the name in the last reply.
	Unread int `json:"unread"`
	// Seen is when that reply arrived.
	Seen time.Time `json:"seen"`
}

// ReadRecord reads the join record at path. A missing file returns false and no error; a file
// that does not parse, or lacks the address or the default name, is an error naming path.
func ReadRecord(path string) (Record, bool, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("boardlink: read join record: %w", err) // names path
	}

	var record Record
	if err := json.Unmarshal(content, &record); err != nil {
		return Record{}, false, fmt.Errorf("boardlink: join record %s does not parse: %w", path, err)
	}
	if record.Address == "" || record.Name == "" {
		return Record{}, false, fmt.Errorf("boardlink: join record %s lacks the address or the name", path)
	}
	return record, true, nil
}

// writeRecord writes record to path atomically with mode 0600, creating its directory when
// missing.
func writeRecord(path string, record Record) error {
	content, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("boardlink: encode join record %s: %w", path, err)
	}
	content = append(content, '\n')
	if err := nodefile.WriteFileAtomicVerbatim(path, bytes.NewReader(content), recordMode); err != nil {
		return fmt.Errorf("boardlink: write join record: %w", err) // names path
	}
	return nil
}

// removeRecord removes the join record at path; one already gone is no error.
func removeRecord(path string) error {
	if err := nodefile.RemoveFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("boardlink: remove join record: %w", err) // names path
	}
	return nil
}
