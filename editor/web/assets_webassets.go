//go:build webassets

package editorweb

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

func assets() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
