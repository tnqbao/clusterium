package assets

import (
	"bytes"
	_ "embed"
)

//go:embed manifest.json
var manifestJSON []byte

// Manifest returns a defensive copy of the embedded asset manifest JSON.
func Manifest() []byte {
	return bytes.Clone(manifestJSON)
}
