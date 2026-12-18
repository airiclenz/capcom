// Package uiweb is capcom ui on the web: the owner of everything `capcom ui --web` sends to a
// browser.
//
// The vendored browser files (assets.go) are xterm.js, its fit addon, its stylesheet and both
// licences, embedded byte-identical to the npm releases that assets/VENDOR.txt names with their
// tarball, integrity value and the sha256 of each file. The two scripts are stored compressed
// with `gzip -9n`; the stylesheet and the licences are stored as they are.
package uiweb
