package store_test

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/airiclenz/capcom/store"
)

// Example opens the capcom store of a git working tree and reads it: the Issue tree, what is
// ready to work on, one Issue in full and a search over Issues and Notes.
func Example() {
	ctx := context.Background()
	root, err := os.MkdirTemp("", "capcom-example-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(root)
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		log.Fatalf("git init: %v\n%s", err, output)
	}

	// Init creates a bare store; Open opens one that exists. A program usually writes Issues
	// through the store, but files written by hand, by git or by capcom are read the same way.
	handle, err := store.Init(ctx, root)
	if err != nil {
		log.Fatal(err)
	}
	defer handle.Close()
	writeExampleFile(root, ".capcom/issues/plan-trip.md", "---\ntitle: Plan the trip\nstatus: open\n"+
		"type: feature\npriority: 1\ncreated: 2026-12-10T10:00:00Z\next:\n  due: 2026-12-24\n---\n\n"+
		"Pick the dates.\n")
	writeExampleFile(root, ".capcom/issues/plan-trip/book-flights.md", "---\ntitle: Book flights\n"+
		"status: open\ntype: task\npriority: 1\ncreated: 2026-12-10T10:00:00Z\n---\n\nCompare the fares.\n")
	writeExampleFile(root, ".capcom/knowledge/travel.md", "---\ntitle: Travel rules\n---\n\n"+
		"Book flights a month ahead.\n")

	tree, err := handle.Tree(ctx, store.TreeOptions{})
	if err != nil {
		log.Fatal(err)
	}
	for _, node := range tree {
		fmt.Println("tree:", node.Issue.ID, "with", node.Children[0].Issue.ID)
	}

	ready, err := handle.Ready(ctx, store.ReadyOptions{})
	if err != nil {
		log.Fatal(err)
	}
	for _, item := range ready {
		fmt.Println("ready:", item.Issue.ID, "unblocks", item.Unblocks)
	}

	trip, err := handle.Issue(ctx, "plan-trip")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("issue:", trip.Title, "due", trip.Ext["due"])

	found, err := handle.Search(ctx, "flights", store.SearchOptions{})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("search:", found.Issues[0].Issue.ID, "and Note", found.Notes[0].Note.ID)
	// Output:
	// tree: plan-trip with book-flights
	// ready: book-flights unblocks [plan-trip]
	// issue: Plan the trip due 2026-12-24
	// search: book-flights and Note travel
}

// writeExampleFile writes content to the file at path below root, creating its directory.
func writeExampleFile(root, path, content string) {
	absolute := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(absolute, []byte(content), 0o644); err != nil {
		log.Fatal(err)
	}
}
