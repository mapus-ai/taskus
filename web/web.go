// Package web holds the built page (Svelte, `npm run build` into dist/)
// embedded into the binary. Without a frontend build dist/ holds only
// .gitkeep, and the server answers the page with a short placeholder.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist is the root of the built page: index.html and assets/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil { // only on an invalid literal path above
		panic(err)
	}
	return sub
}
