// Package web embeds the SvelteKit build from ui/ (output in dist/app).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// UI returns the built web UI, or nil if ui/ was not built.
func UI() fs.FS {
	sub, err := fs.Sub(dist, "dist/app")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "200.html"); err != nil {
		return nil
	}
	return sub
}
