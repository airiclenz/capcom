// Package uiweb is capcom ui on the web: the owner of everything `capcom ui --web` sends to a
// browser.
//
// The vendored browser files (assets.go) are xterm.js, its fit addon, its stylesheet and both
// licences, embedded byte-identical to the npm releases that assets/VENDOR.txt names with their
// tarball, integrity value and the sha256 of each file. The two scripts are stored compressed
// with `gzip -9n`; the stylesheet and the licences are stored as they are.
//
// The page (static.go) is index.html and app.js, embedded beside them and served with them on
// fixed GET paths: index.html opens xterm.js full-window with its default dark theme and the
// browser's monospace font, and app.js connects the websocket at /ws, sends the terminal's size
// as a text frame on open and after every fit, writes the text of an OSC 52 sequence to the
// browser's clipboard and never answers a request to read it, and replaces the terminal with one
// line saying why the session ended. Binding: the page's Content-Security-Policy sets script-src and
// connect-src to 'self' only, never default-src or style-src, because xterm.js creates <style>
// elements and calls insertRule, so a style policy blanks the terminal; static_test.go pins the
// exact value.
//
// The routes (routes.go) are those files and a Session route at /ws; RecordPath names the
// server record, `<git-dir>/capcom/ui-web.json`. Each browser session (session.go) runs one
// capcom ui program on a store and an index of its own: it waits up to 5s for the first size
// frame, then runs read-only unless writes are allowed, never with the editor or the host
// clipboard. Binary frames carry keys in and the screen out; each later size frame resizes the
// program, and a text frame that is not a size closes the session with 1008.
package uiweb
