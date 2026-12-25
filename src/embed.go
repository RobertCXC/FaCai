package src

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend/dist
var frontendDist embed.FS

// FrontendDist returns the embedded built frontend assets rooted at frontend/dist.
func FrontendDist() (fs.FS, error) {
	return fs.Sub(frontendDist, "frontend/dist")
}
