package index

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Stamp is what the index recorded of one indexed Issue or Note: the path of its file, relative
// to the working tree root with forward slashes, and the etag of the content the refresh read.
// Two Stamps of one id differ when its file moved or its content changed.
type Stamp struct {
	Path string
	ETag string
}

// Stamps is every Issue and Note the queries see, each kind by id, as the index held them at
// Generation. A file left out for a repeated id or with problems is not in it.
type Stamps struct {
	// Generation is the token of the latest refresh that wrote to the index, "" when no refresh of
	// this capcom has written to it yet.
	Generation string
	Issues     map[string]Stamp
	Notes      map[string]Stamp
}

// Generation returns the token the latest refresh that wrote to the index left: every such
// refresh, from this process or another, replaces it with a new one, while a refresh that finds
// nothing to write leaves it. Equal tokens mean the rows Stamps reads are unchanged; "" means no
// refresh of this capcom has written to the index yet, so it tells nothing.
func (x *Index) Generation() (generation string, err error) {
	err = x.snapshot(func(q querier) error {
		generation, err = readGeneration(q)
		return err
	})
	return generation, err
}

// Stamps reads the Stamp of every Issue and Note the queries see, with the generation they belong
// to, in one read transaction.
func (x *Index) Stamps() (stamps Stamps, err error) {
	err = x.snapshot(func(q querier) error {
		if stamps.Generation, err = readGeneration(q); err != nil {
			return err
		}
		if stamps.Issues, err = x.readStamps(q, issueNodes, ""); err != nil {
			return err
		}
		stamps.Notes, err = x.readStamps(q, noteNodes, "")
		return err
	})
	return stamps, err
}

// StampsOf reads, in one read transaction, the part of Stamps the files at paths hold: the Stamp
// of every Issue and Note the queries see whose file is at one of paths, relative to the working
// tree root with forward slashes, with the generation they belong to. A path with no such Issue
// or Note, gone or left out, adds nothing.
func (x *Index) StampsOf(paths []string) (stamps Stamps, err error) {
	encoded, err := json.Marshal(paths)
	if err != nil {
		return Stamps{}, fmt.Errorf("%s: read stamps: %w", Path(x.store), err)
	}
	const atPaths = ` AND node.path IN (SELECT value FROM json_each(?))`
	err = x.snapshot(func(q querier) error {
		if stamps.Generation, err = readGeneration(q); err != nil {
			return err
		}
		if stamps.Issues, err = x.readStamps(q, issueNodes, atPaths, string(encoded)); err != nil {
			return err
		}
		stamps.Notes, err = x.readStamps(q, noteNodes, atPaths, string(encoded))
		return err
	})
	return stamps, err
}

// StampsChangedSince tells a caller that read the Stamps at generation since which of them the
// refresh report describes can have changed. When that refresh found the index at since, paths
// are the files whose Stamp it may have changed, so the Stamps read at since, with those
// StampsOf(paths) gives in place of the ones at paths, are the Stamps at left, the generation it
// left. isKnown is false when since is "", or when the refresh found the index at another
// generation or rebuilt it: then any Stamp may differ from the ones read at since.
func (report Report) StampsChangedSince(since string) (paths []string, left string, isKnown bool) {
	if since == "" || report.foundGeneration != since {
		return nil, "", false
	}
	return report.stampPaths, report.generation, true
}

// readStamps reads the Stamp of every node of nodes the queries see, by id, narrowed by
// condition, a clause starting with AND over node, which args fill in.
func (x *Index) readStamps(
	q querier,
	nodes nodeTable,
	condition string,
	args ...any,
) (map[string]Stamp, error) {
	rows, err := q.QueryContext(context.Background(), `SELECT node.id, files.path, files.etag
		FROM `+nodes.table+` AS node JOIN files ON files.path = node.path
		WHERE node.excluded = 0`+condition, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: read %s stamps: %w", Path(x.store), nodes.kind, err)
	}
	defer rows.Close()
	stamps := map[string]Stamp{}
	for rows.Next() {
		var id string
		var stamp Stamp
		if err := rows.Scan(&id, &stamp.Path, &stamp.ETag); err != nil {
			return nil, fmt.Errorf("%s: read %s stamps: %w", Path(x.store), nodes.kind, err)
		}
		stamps[id] = stamp
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: read %s stamps: %w", Path(x.store), nodes.kind, err)
	}
	return stamps, nil
}

// readGeneration reads the generation token from the meta table, "" when it holds none.
func readGeneration(q querier) (string, error) {
	var generation string
	err := q.QueryRowContext(
		context.Background(),
		`SELECT value FROM meta WHERE key = ?`,
		metaGeneration,
	).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read index generation: %w", err)
	}
	return generation, nil
}

// renewGeneration records a new generation token, so every reader learns that this refresh wrote.
func (r *refresher) renewGeneration() error {
	_, err := r.tx.ExecContext(
		r.ctx,
		`INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`,
		metaGeneration,
		rand.Text(),
	)
	if err != nil {
		return fmt.Errorf("write index generation: %w", err)
	}
	return nil
}
