package index

import (
	"context"
	"crypto/rand"
	"database/sql"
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
		if stamps.Issues, err = x.readStamps(q, issueNodes); err != nil {
			return err
		}
		stamps.Notes, err = x.readStamps(q, noteNodes)
		return err
	})
	return stamps, err
}

// readStamps reads the Stamp of every node of nodes the queries see, by id.
func (x *Index) readStamps(q querier, nodes nodeTable) (map[string]Stamp, error) {
	rows, err := q.QueryContext(context.Background(), `SELECT node.id, files.path, files.etag
		FROM `+nodes.table+` AS node JOIN files ON files.path = node.path
		WHERE node.excluded = 0`)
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
