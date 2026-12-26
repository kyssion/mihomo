package webui

import (
	"embed"
	"io/fs"
)

//go:generate sh -c "cd ../../../web && pnpm install --frozen-lockfile && pnpm build"

//go:embed all:dist
var distFS embed.FS

// FS returns the embedded production build of the built-in web console.
func FS() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
