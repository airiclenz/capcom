package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"github.com/airiclenz/capcom/internal/config"
)

// schemaVersion identifies the table layout below. Bump it whenever the layout or the meaning of a
// column changes: an index recorded under another version is dropped and rebuilt.
const schemaVersion = 16

// Keys of the meta table.
const (
	metaSchemaVersion = "schema_version"
	metaConfigHash    = "config_hash"
	// metaGeneration is a token every refresh that writes replaces with a new one, so a caller
	// tells from it alone whether the indexed rows may have changed since it last read them.
	metaGeneration = "generation"
)

// The kind of a node file, kept in files.kind and in every table both kinds share.
const (
	kindIssue = "issue"
	kindNote  = "note"
)

// nodeTable is the table holding the nodes of one kind, by id, with their excluded flag.
type nodeTable struct {
	kind  string
	table string
}

// Node tables of the issue tree and the Knowledge tree. Ids are unique within one kind only: an
// issue and a Note may share an id.
var (
	issueNodes = nodeTable{kind: kindIssue, table: "issues"}
	noteNodes  = nodeTable{kind: kindNote, table: "notes"}
)

// schemaStatements create the index tables. Every row of rowTables hangs off a node file by path,
// the worktree-relative path of the file it came from; files.etag is the etag of the content the
// refresh read, "" for a file it could not read; issues.excluded and notes.excluded mark a
// parsed node that a repeated id keeps out of every query, as file_verdicts records it;
// issues.standing is the issue's own standing mark; issues.ext is its ext map as formatExt writes
// it, last so that no query reads past it to another column; notes.retired is the Note's own
// retired flag, never its ancestors'. labels, aliases and fts are shared by issues and Notes and
// carry the kind of the file each row came from; fts holds the id, title and body of each node for
// full-text search, each row with the rowid of its file's files row; related holds the related links of issues as written, in file order; refs
// holds the Refs of Notes in file order; supersedes holds the superseded-by ids of Notes as
// written, in file order; claims holds, by kind, every name a file with problems, a file the walk
// leaves out unread, or a node file under a directory the walk leaves out claims (its id and its
// aliases), in file order, for the membership verdicts to decide from, each row with the file's
// parse state as tree reads it (one of parseStateNames).
// file_verdicts and name_verdicts hold the membership verdicts of the latest refresh that wrote,
// brought to the verdicts decided again by each refresh with changes to write, row by row where
// they differ, in the transaction that writes the rows they are decided from; a refresh that finds nothing to write leaves them as they are, deciding them
// again only when they refuse a name or leave a file out, for their warnings. file_verdicts holds,
// by kind, every node file the walk found, kept or left out for a repeated id it has or lies
// below, and name_verdicts every name of a kind that must not be resolved, why, and the conflict
// that refuses it (its file in path, the other file claiming it in other, or "" when none does).
var schemaStatements = []string{
	`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	`CREATE TABLE files (
		path TEXT PRIMARY KEY,
		kind TEXT NOT NULL,
		size INTEGER NOT NULL,
		mtime INTEGER NOT NULL,
		ctime INTEGER NOT NULL,
		identity TEXT NOT NULL,
		refreshed INTEGER NOT NULL,
		problems TEXT,
		etag TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE issues (
		path TEXT PRIMARY KEY,
		id TEXT NOT NULL,
		parent TEXT NOT NULL,
		status TEXT NOT NULL,
		category TEXT NOT NULL,
		type TEXT NOT NULL,
		priority INTEGER NOT NULL,
		plan TEXT NOT NULL,
		created TEXT NOT NULL,
		closed TEXT NOT NULL,
		reason TEXT NOT NULL,
		title TEXT NOT NULL,
		standing INTEGER NOT NULL DEFAULT 0,
		excluded INTEGER NOT NULL DEFAULT 0,
		ext TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX issues_by_id ON issues (id)`,
	`CREATE INDEX issues_by_parent ON issues (parent)`,
	`CREATE TABLE notes (
		path TEXT PRIMARY KEY,
		id TEXT NOT NULL,
		parent TEXT NOT NULL,
		title TEXT NOT NULL,
		retired INTEGER NOT NULL DEFAULT 0,
		excluded INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX notes_by_id ON notes (id)`,
	`CREATE INDEX notes_by_parent ON notes (parent)`,
	`CREATE TABLE labels (path TEXT NOT NULL, kind TEXT NOT NULL, label TEXT NOT NULL)`,
	`CREATE INDEX labels_by_path ON labels (path)`,
	`CREATE TABLE deps (path TEXT NOT NULL, from_id TEXT NOT NULL, to_id TEXT NOT NULL)`,
	`CREATE INDEX deps_by_path ON deps (path)`,
	`CREATE TABLE related (path TEXT NOT NULL, from_id TEXT NOT NULL, to_id TEXT NOT NULL)`,
	`CREATE INDEX related_by_path ON related (path)`,
	`CREATE INDEX related_by_to_id ON related (to_id)`,
	`CREATE TABLE aliases (path TEXT NOT NULL, kind TEXT NOT NULL, alias TEXT NOT NULL)`,
	`CREATE INDEX aliases_by_path ON aliases (path)`,
	`CREATE TABLE refs (path TEXT NOT NULL, ref TEXT NOT NULL)`,
	`CREATE INDEX refs_by_path ON refs (path)`,
	`CREATE TABLE supersedes (path TEXT NOT NULL, from_id TEXT NOT NULL, to_id TEXT NOT NULL)`,
	`CREATE INDEX supersedes_by_path ON supersedes (path)`,
	`CREATE TABLE claims (path TEXT NOT NULL, kind TEXT NOT NULL, name TEXT NOT NULL, parse TEXT NOT NULL)`,
	`CREATE INDEX claims_by_path ON claims (path)`,
	`CREATE TABLE file_verdicts (
		path TEXT PRIMARY KEY,
		kind TEXT NOT NULL,
		id TEXT NOT NULL,
		verdict TEXT NOT NULL
	)`,
	`CREATE INDEX file_verdicts_by_kind_id ON file_verdicts (kind, id)`,
	`CREATE TABLE name_verdicts (
		kind TEXT NOT NULL,
		name TEXT NOT NULL,
		refusal TEXT NOT NULL,
		path TEXT NOT NULL,
		other TEXT NOT NULL,
		is_alias INTEGER NOT NULL,
		is_other_alias INTEGER NOT NULL,
		PRIMARY KEY (kind, name)
	)`,
	`CREATE VIRTUAL TABLE fts USING fts5 (path UNINDEXED, kind UNINDEXED, id, title, body)`,
	// The id column weighs nothing in the rank, so a hit found only by a word of its id is found
	// and ranked after every hit on the title or body.
	`INSERT INTO fts (fts, rank) VALUES ('rank', 'bm25(0.0, 0.0, 0.0, 1.0, 1.0)')`,
}

// rowTables are the tables holding one file's rows, cleared by path when the file changes or goes.
// fts holds one file's rows too, but is cleared by its files row's rowid (forget).
var rowTables = []string{"files", "issues", "notes", "labels", "deps", "related", "aliases", "refs", "supersedes", "claims"}

// configHash fingerprints the parts of the store the indexed rows depend on: the status map
// (each status's category is stored, ADR 0003), the declared types (Validate decides which files
// are excluded by them) and issueRoots, the roots the issue tree is stored across relative to the
// working tree root (the membership verdicts are decided per root), so a change of roots rebuilds
// the index and a refresh that finds nothing to write can trust the stored verdicts.
func configHash(cfg config.Config, issueRoots []string) string {
	hash := sha256.New()
	for _, status := range cfg.Statuses {
		fmt.Fprintf(hash, "status %q %q\n", status.Name, status.Category)
	}
	for _, issueType := range cfg.Types {
		fmt.Fprintf(hash, "type %q\n", issueType)
	}
	for _, root := range issueRoots {
		fmt.Fprintf(hash, "issue root %q\n", root)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// ensureSchema makes the database match the current schema version and config hash, dropping and
// recreating every table when it does not or when isForced is set. It reports whether it rebuilt.
func ensureSchema(ctx context.Context, tx *sql.Tx, hash string, isForced bool) (bool, error) {
	if !isForced {
		isCurrent, err := isSchemaCurrent(ctx, tx, hash)
		if err != nil || isCurrent {
			return false, err
		}
	}
	if err := dropTables(ctx, tx); err != nil {
		return false, err
	}
	for _, statement := range schemaStatements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return false, fmt.Errorf("create index schema: %w", err)
		}
	}
	meta := map[string]string{
		metaSchemaVersion: strconv.Itoa(schemaVersion),
		metaConfigHash:    hash,
	}
	for key, value := range meta {
		if _, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?)`, key, value); err != nil {
			return false, fmt.Errorf("write index meta: %w", err)
		}
	}
	return true, nil
}

// isSchemaCurrent reports whether the database was recorded under this schema version and config
// hash. A database without a meta table, a new one included, is not current.
func isSchemaCurrent(ctx context.Context, tx *sql.Tx, hash string) (bool, error) {
	var tables int
	err := tx.QueryRowContext(
		ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'meta'`,
	).Scan(&tables)
	if err != nil || tables == 0 {
		return false, err
	}

	recorded := map[string]string{}
	rows, err := tx.QueryContext(ctx, `SELECT key, value FROM meta`)
	if err != nil {
		return false, fmt.Errorf("read index meta: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return false, fmt.Errorf("read index meta: %w", err)
		}
		recorded[key] = value
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("read index meta: %w", err)
	}
	return recorded[metaSchemaVersion] == strconv.Itoa(schemaVersion) && recorded[metaConfigHash] == hash, nil
}

// IsSchemaForeign reports whether the index now holds a schema version other than this binary's:
// another capcom version rebuilt it since this Index last refreshed. A long-lived caller checks it
// before Refresh, which would otherwise rebuild the index back. An index with no recorded version
// is not foreign.
func (x *Index) IsSchemaForeign() (bool, error) {
	var isForeign bool
	err := x.snapshot(func(q querier) error {
		ctx := context.Background()
		var tables int
		err := q.QueryRowContext(
			ctx,
			`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'meta'`,
		).Scan(&tables)
		if err != nil || tables == 0 {
			return err
		}
		var recorded string
		err = q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaSchemaVersion).Scan(&recorded)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		isForeign = recorded != strconv.Itoa(schemaVersion)
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("read index schema version: %w", err)
	}
	return isForeign, nil
}

// dropTables drops every table, whatever schema version created it. Virtual tables go first,
// since dropping one also drops its shadow tables.
func dropTables(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
		ORDER BY sql LIKE 'CREATE VIRTUAL TABLE%' DESC, name`)
	if err != nil {
		return fmt.Errorf("list index tables: %w", err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("list index tables: %w", err)
		}
		names = append(names, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("list index tables: %w", err)
	}
	for _, name := range names {
		if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS "`+name+`"`); err != nil {
			return fmt.Errorf("drop index table %s: %w", name, err)
		}
	}
	return nil
}
