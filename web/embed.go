package web

import (
	"embed"
	"io/fs"
)

//go:embed all:out
var assets embed.FS

func Dist() fs.FS {
	sub, err := fs.Sub(assets, "out")
	if err != nil {
		return assets
	}
	return sub
}
