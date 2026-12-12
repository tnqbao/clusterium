//go:build webui

package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:out
var distFS embed.FS

// DistFS returns the embedded static frontend filesystem rooted at out/.
func DistFS() (fs.FS, error) {
	return fs.Sub(distFS, "out")
}
