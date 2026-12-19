package uiweb

import (
	"context"
	"path/filepath"

	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/ui"
	"github.com/airiclenz/capcom/internal/websrv"
)

// sessionPath is the path of the Session route the page connects its websocket to.
const sessionPath = "/ws"

// recordFileName is the name of the web UI's server record in the index directory.
const recordFileName = "ui-web.json"

// Options configure the routes of capcom ui --web. Dir is a directory inside the worktree each
// browser session opens its store from. Tab, ID and IsTabGiven are where every new session opens,
// as ui.Options takes them. AllowWrites lets a session write to issues and post to the board;
// false, every session is read-only. NoColor draws without any colour, and Version is the release
// version the tab bar names, both as ui.Options takes them.
type Options struct {
	Dir         string
	Tab         ui.Tab
	ID          string
	IsTabGiven  bool
	AllowWrites bool
	NoColor     bool
	Version     string
}

// Routes returns the routes of capcom ui --web: the page and its static files, and a Session
// route at /ws that runs one capcom ui program per browser session, for options. The error names
// an embedded file that could not be read.
func Routes(options Options) ([]websrv.Route, error) {
	routes, err := staticRoutes()
	if err != nil {
		return nil, err
	}
	return append(routes, websrv.Route{
		Method: methodGet,
		Path:   sessionPath,
		Session: func(ctx context.Context, conn *websrv.Conn) {
			runSession(ctx, conn, options, firstSizeWait)
		},
	}), nil
}

// RecordPath returns where the server record of s's web UI lives: `<git-dir>/capcom/ui-web.json`,
// in the index directory, per worktree and never committed.
func RecordPath(s *store.Store) string {
	return filepath.Join(index.Dir(s), recordFileName)
}
