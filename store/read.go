package store

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/tree"
)

// Issue returns the Issue ref names, read from its file: ref is its id, one of its aliases or a
// prefix of one id, as the capcom command resolves an Issue argument, and an open or a closed
// Issue answers to it alike. A name nothing answers to fails with ErrNotFound, and a prefix of
// several ids with an *AmbiguousError.
func (s *Store) Issue(ctx context.Context, ref string) (Issue, error) {
	var found Issue
	err := s.read(ctx, func(shared *sharedRoot) error {
		entry, err := shared.index.Resolve(ref)
		if err != nil {
			return fromResolve(err)
		}
		reading, err := readNode(ctx, shared, nodestore.IssueReader(shared.store.Config), entry.Path)
		if err != nil {
			return err
		}
		found = issueFrom(entry, reading.Node, reading.ETag, shared.store.Config)
		return nil
	})
	return found, err
}

// Note returns the Note ref names, read from its file: ref is its id, one of its aliases or a
// prefix of one id, and when none of those match, its title, the part of its title before the
// first colon or the title as a slug, as `capcom know show` resolves a Note argument. A retired
// Note answers like any other. A name nothing answers to fails with ErrNotFound, and a prefix of
// several ids or a title several Notes share with an *AmbiguousError.
func (s *Store) Note(ctx context.Context, ref string) (Note, error) {
	var found Note
	err := s.read(ctx, func(shared *sharedRoot) error {
		entry, err := shared.index.ResolveNoteByTitle(ref)
		if err != nil {
			return fromResolve(err)
		}
		reading, err := readNode(ctx, shared, nodestore.NoteReader(), entry.Path)
		if err != nil {
			return err
		}
		found = noteFrom(entry, reading.Node, reading.ETag)
		return nil
	})
	return found, err
}

// Resolve returns the id of the Issue name names, as Issue resolves it: its id, one of its aliases
// or a prefix of one id. It fails as Issue does.
func (s *Store) Resolve(ctx context.Context, name string) (string, error) {
	var id string
	err := s.read(ctx, func(shared *sharedRoot) error {
		entry, err := shared.index.Resolve(name)
		if err != nil {
			return fromResolve(err)
		}
		id = entry.ID
		return nil
	})
	return id, err
}

// IDTaken reports whether an Issue, open or closed, or a Note already has id as its id or one of
// its aliases, a file with problems included. capcom never invents ids: a program that creates
// Issues picks one, checks it with ValidID, and asks IDTaken before it creates. id is looked up
// exactly as given.
func (s *Store) IDTaken(ctx context.Context, id string) (bool, error) {
	var isTaken bool
	err := s.read(ctx, func(shared *sharedRoot) error {
		claimed, err := shared.index.IsNameClaimed(id)
		isTaken = claimed
		return err
	})
	return isTaken, err
}

// Config returns the statuses, with their categories, and the Issue types the store's config.yaml
// declares, as it reads now.
func (s *Store) Config(ctx context.Context) (Config, error) {
	var cfg Config
	err := s.call(ctx, func(shared *sharedRoot) error {
		cfg = configFrom(shared.store.Config)
		return nil
	})
	return cfg, err
}

// ValidID reports whether text can be an id: a kebab slug of one to four lowercase words or
// numbers, at most 40 characters long. It fails with an error matching ErrInvalidID that names the
// first rule text breaks.
func ValidID(text string) error {
	err := tree.ValidateID(text)
	if err == nil {
		return nil
	}
	return &mappedError{sentinel: ErrInvalidID, cause: err}
}

// read runs fn as call does, once the shared index is brought up to date with the files on disk,
// so fn sees a change made outside the package, and the handle has noted for Refresh what that
// refresh or another since the handle last looked found. It gives up with ctx's error when ctx
// ends during the refresh.
func (s *Store) read(ctx context.Context, fn func(shared *sharedRoot) error) error {
	return s.call(ctx, func(shared *sharedRoot) error {
		if _, err := shared.index.Refresh(); err != nil {
			return err
		}
		if err := s.changes.observe(shared.index); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return fn(shared)
	})
}

// readNode reads the node file at path, relative to the working tree root with forward slashes,
// through reader. A file that cannot be read or does not parse fails, naming the file.
func readNode[T any](
	ctx context.Context,
	shared *sharedRoot,
	reader nodestore.Reader[T],
	path string,
) (nodestore.Reading[T], error) {
	if err := ctx.Err(); err != nil {
		return nodestore.Reading[T]{}, err
	}
	absolute := filepath.Join(shared.store.WorktreeRoot, filepath.FromSlash(path))
	reading, err := reader.Read(absolute, path)
	if err != nil {
		return nodestore.Reading[T]{}, err
	}
	if !reading.IsParsed() {
		return nodestore.Reading[T]{}, errors.New(reading.Findings()[0].String())
	}
	return reading, nil
}
