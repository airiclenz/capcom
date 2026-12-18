package uiweb

import (
	"context"
	"embed"
	"fmt"

	"github.com/airiclenz/capcom/internal/websrv"
)

// statusOK is the status of every static response.
const statusOK = 200

// methodGet is the method of every static route.
const methodGet = "GET"

// The content types of the static files.
const (
	contentTypeHTML       = "text/html; charset=utf-8"
	contentTypeJavaScript = "text/javascript; charset=utf-8"
	contentTypeCSS        = "text/css; charset=utf-8"
	contentTypeText       = "text/plain; charset=utf-8"
)

// staticFile is one embedded file served as it is stored at a fixed path.
type staticFile struct {
	path        string
	files       embed.FS
	name        string
	contentType string
	// isGzip marks a file stored compressed with gzip -9n, sent with "Content-Encoding: gzip".
	isGzip bool
}

// staticFiles are the page and every file it loads, with both licences.
var staticFiles = []staticFile{
	{path: "/", files: pageFiles, name: pageFile, contentType: contentTypeHTML},
	{path: "/assets/app.js", files: pageFiles, name: pageScriptFile, contentType: contentTypeJavaScript},
	{path: "/assets/xterm.js", files: assets, name: xtermScriptFile, contentType: contentTypeJavaScript, isGzip: true},
	{path: "/assets/addon-fit.js", files: assets, name: fitAddonScriptFile, contentType: contentTypeJavaScript, isGzip: true},
	{path: "/assets/xterm.css", files: assets, name: xtermStylesheetFile, contentType: contentTypeCSS},
	{path: "/assets/LICENSE.xterm.txt", files: assets, name: xtermLicenceFile, contentType: contentTypeText},
	{path: "/assets/LICENSE.addon-fit.txt", files: assets, name: fitAddonLicenceFile, contentType: contentTypeText},
}

// staticRoutes returns one GET route per static file, each answering 200 with the file's bytes
// as stored. The files are read once, here; the error names the embedded file it could not read.
func staticRoutes() ([]websrv.Route, error) {
	routes := make([]websrv.Route, 0, len(staticFiles))
	for _, file := range staticFiles {
		body, err := file.files.ReadFile(file.name)
		if err != nil {
			return nil, fmt.Errorf("uiweb: read embedded %s: %w", file.name, err)
		}
		response := websrv.Response{
			Status:      statusOK,
			ContentType: file.contentType,
			IsGzip:      file.isGzip,
			Body:        body,
		}
		routes = append(routes, websrv.Route{
			Method: methodGet,
			Path:   file.path,
			Handle: func(context.Context, *websrv.Request) websrv.Response { return response },
		})
	}
	return routes, nil
}
