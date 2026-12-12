//go:build !webui

package frontend

import "io/fs"

// DistFS returns nil when built without the webui build tag.
func DistFS() (fs.FS, error) {
	return nil, nil
}
