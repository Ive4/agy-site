package web

import (
	"embed"
	"io/fs"
)

//go:embed all:admin/dist
var AdminFS embed.FS

//go:embed all:viewer/dist
var ViewerFS embed.FS

//go:embed mcp-app/dist/panel.html
var MCPAppHTML []byte

// AdminDistFS returns an fs.FS rooted at admin/dist.
func AdminDistFS() (fs.FS, error) {
	return fs.Sub(AdminFS, "admin/dist")
}

// ViewerDistFS returns an fs.FS rooted at viewer/dist.
func ViewerDistFS() (fs.FS, error) {
	return fs.Sub(ViewerFS, "viewer/dist")
}
