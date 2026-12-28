package webui

import (
	"embed"
	"io/fs"
)

// assetsFS holds the built frontend. The build script copies dist/ here; the
// committed .gitkeep keeps the embed pattern valid before the first build.
//
//go:embed all:assets
var assetsFS embed.FS

// EmbeddedAssets returns the embedded frontend filesystem rooted at the
// directory holding index.html.
func EmbeddedAssets() fs.FS {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		return assetsFS
	}
	return sub
}
