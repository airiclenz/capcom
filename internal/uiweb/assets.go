package uiweb

import "embed"

// The vendored browser files, by their paths in assets. assets/VENDOR.txt names the upstream
// release and file each one comes from, with its sha256.
const (
	// xtermScriptFile is the UMD build of xterm.js, which sets globalThis.Terminal, stored
	// compressed with gzip -9n.
	xtermScriptFile = "assets/xterm.js.gz"

	// fitAddonScriptFile is the UMD build of xterm.js's fit addon, which sets
	// globalThis.FitAddon, stored compressed with gzip -9n.
	fitAddonScriptFile = "assets/addon-fit.js.gz"

	// xtermStylesheetFile is xterm.js's stylesheet.
	xtermStylesheetFile = "assets/xterm.css"

	// xtermLicenceFile is xterm.js's licence, MIT.
	xtermLicenceFile = "assets/LICENSE.xterm.txt"

	// fitAddonLicenceFile is the fit addon's own licence, MIT.
	fitAddonLicenceFile = "assets/LICENSE.addon-fit.txt"

	// vendorManifestFile names, for every other file in assets, its upstream package, version,
	// tarball, integrity value and sha256.
	vendorManifestFile = "assets/VENDOR.txt"
)

// assets holds the vendored browser files, read-only and compiled into the binary.
//
//go:embed assets
var assets embed.FS

// The page's own files, by their paths in the package directory.
const (
	// pageFile is the page: it loads xterm.js, its fit addon, its stylesheet and pageScriptFile,
	// and holds no inline script.
	pageFile = "index.html"

	// pageScriptFile runs the terminal in the page and wires it to the websocket at /ws.
	pageScriptFile = "app.js"
)

// pageFiles holds the page and its script, read-only and compiled into the binary.
//
//go:embed index.html app.js
var pageFiles embed.FS
