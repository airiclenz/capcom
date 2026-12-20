package cli

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/uiweb"
	"github.com/airiclenz/capcom/internal/websrv"
)

// The flags of capcom ui --web.
const (
	flagWeb         = "web"
	flagIdle        = "idle"
	flagAllowWrites = "allow-writes"
)

// The bounds of capcom ui --web: how long it waits with no browser by default and at the least,
// and how many browser sessions it serves at once.
const (
	defaultWebIdle = 30 * time.Minute
	minimumWebIdle = time.Minute
	webMaxSessions = 4
)

// webUIKind is the --json kind of capcom ui --web's result.
const webUIKind = "ui-web"

// thisHostPlaceholder stands in a printed command or address for the serving machine's name, which
// the user puts there.
const thisHostPlaceholder = "<this-host>"

// loopbackHost is the address both servers listen on by default, and the one where a client on the
// serving machine reaches a server that listens on every address.
const loopbackHost = "127.0.0.1"

// The lines capcom ui --web prints: the URL and the ssh -L form on stdout, the warning of a second
// launch given settings it cannot apply, and the one stderr line of each way the server stops.
const (
	webURLLine         = "web ui: %s\n"
	webTunnelLine      = "from another machine: ssh -L %s:%s " + thisHostPlaceholder + ", then %s\n"
	webTunnelSameURL   = "open the same URL"
	webSettingsWarning = "a web ui is already running: its settings stand"
	webIdleLine        = "web ui: stopped: no browser for %s\n"
	webAnchorGoneLine  = "web ui: stopped: the process that started it is gone\n"
	webStoppedLine     = "web ui: stopped\n"
)

// serveWeb runs the web UI's server in the foreground, as websrv.Serve does. It is a seam: the CLI
// tests stand a fake in for it, or wrap it to end the real one.
var serveWeb = websrv.Serve

// webRoutes builds the web UI's routes, as uiweb.Routes does. It is a seam: the CLI tests wrap it
// to see the options capcom ui --web passes.
var webRoutes = uiweb.Routes

// webFlags are capcom ui's flags for serving the UI to a browser.
type webFlags struct {
	isWeb         bool
	idle          time.Duration
	isAllowWrites bool
}

// register adds the flags to cmd.
func (f *webFlags) register(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.isWeb, flagWeb, false, "serve the UI to a browser instead of this terminal")
	cmd.Flags().DurationVar(&f.idle, flagIdle, defaultWebIdle, "with --web, stop after this long with no browser; at least 1m")
	cmd.Flags().BoolVar(&f.isAllowWrites, flagAllowWrites, false, "with --web, let browser sessions write to issues and post to the board")
}

// validate refuses --idle or --allow-writes without --web, and an --idle under minimumWebIdle,
// as usage errors.
func (f *webFlags) validate(cmd *cobra.Command) error {
	if !f.isWeb {
		for _, name := range []string{flagIdle, flagAllowWrites} {
			if cmd.Flags().Changed(name) {
				return output.UsageErrorf("--%s applies only with --%s", name, flagWeb)
			}
		}
		return nil
	}
	if f.idle < minimumWebIdle {
		return output.UsageErrorf("--%s must be at least %s, got %s", flagIdle, durationText(minimumWebIdle), durationText(f.idle))
	}
	return nil
}

// isSettingGiven reports whether the command line sets --idle or --allow-writes, which a second
// launch cannot apply to the server already running.
func (f *webFlags) isSettingGiven(cmd *cobra.Command) bool {
	return cmd.Flags().Changed(flagIdle) || cmd.Flags().Changed(flagAllowWrites)
}

// webUIData is the data of capcom ui --web's --json envelope: the URL a browser opens, the port
// it listens on, the serving process and whether the server was already running.
type webUIData struct {
	URL    string `json:"url"`
	Port   int    `json:"port"`
	PID    int    `json:"pid"`
	Reused bool   `json:"reused"`
}

// runWebUI serves the UI to a browser in the foreground until the server stops: on idle, on the
// end of the process that started it (the holder anchor) and on SIGINT or SIGTERM. It closes the
// command's own index first, since each browser session opens its own. It prints the server's URL
// once the server is up, or the live server's when this worktree already has one, and exits 0 on
// every stop with one stderr line saying why.
func (a *app) runWebUI(cmd *cobra.Command, options uiweb.Options, flags *webFlags) error {
	options.Dir = a.store.WorktreeRoot
	options.AllowWrites = flags.isAllowWrites
	routes, err := webRoutes(options)
	if err != nil {
		return err
	}
	if err := a.closeIndex(); err != nil {
		return err
	}
	a.issueIndex = nil

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var announceErr error
	exit, err := serveWeb(ctx, websrv.Config{
		RecordPath:  uiweb.RecordPath(a.store),
		Auth:        websrv.AuthCookie,
		Idle:        flags.idle,
		Anchor:      a.holderProcess(),
		MaxSessions: webMaxSessions,
		Routes:      routes,
		Announce: func(instance websrv.Instance) {
			// A URL nobody can read serves no one: stop the server at once.
			if announceErr = a.emitWebUI(cmd, instance, false, nil); announceErr != nil {
				stop()
			}
		},
	})
	if err != nil {
		return err
	}
	if announceErr != nil {
		return announceErr
	}
	return a.reportWebExit(cmd, exit, flags)
}

// reportWebExit tells how the server ended: for a server already live, its URL, with
// webSettingsWarning when the command line set what it cannot apply; for its own server, the one
// stderr line of the reason.
func (a *app) reportWebExit(cmd *cobra.Command, exit websrv.Exit, flags *webFlags) error {
	var line string
	switch exit.Reason {
	case websrv.AlreadyLive:
		var warnings []string
		if flags.isSettingGiven(cmd) {
			warnings = []string{webSettingsWarning}
		}
		return a.emitWebUI(cmd, exit.Instance, true, warnings)
	case websrv.Idle:
		line = fmt.Sprintf(webIdleLine, durationText(flags.idle))
	case websrv.AnchorGone:
		line = webAnchorGoneLine
	default:
		line = webStoppedLine
	}
	_, err := io.WriteString(a.stderr, line)
	return err
}

// emitWebUI prints the server's URL and the ssh -L form that reaches it from another machine, or
// with --json the ui-web envelope; isReused marks a server that was already running.
func (a *app) emitWebUI(cmd *cobra.Command, instance websrv.Instance, isReused bool, warnings []string) error {
	_, port, err := net.SplitHostPort(instance.Addr)
	if err != nil {
		return fmt.Errorf("web ui: address %q: %w", instance.Addr, err)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil {
		return fmt.Errorf("web ui: address %q: port %q is not a number", instance.Addr, port)
	}
	return a.emit(cmd, output.Result{
		Kind:     webUIKind,
		Data:     webUIData{URL: instance.URL(), Port: portNumber, PID: instance.PID, Reused: isReused},
		Text:     fmt.Sprintf(webURLLine, instance.URL()) + tunnelLine(port, loopbackHost, webTunnelSameURL),
		Warnings: warnings,
	})
}

// tunnelLine is the line that tells how to reach a server listening on port from another
// machine, through ssh -L; capcom ui --web and capcom board open both print it. targetHost is the
// host the serving machine itself reaches the server at, an IPv6 one without brackets, and nextStep
// what to do once the tunnel is up.
func tunnelLine(port, targetHost, nextStep string) string {
	return fmt.Sprintf(webTunnelLine, port, net.JoinHostPort(targetHost, port), nextStep)
}

// durationText renders d as time.Duration does without its trailing zero units: `30m`, `2h`,
// `1h30m`, `59s`.
func durationText(d time.Duration) string {
	text := d.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}
	return text
}
