package frontend

import (
	"embed"
	"io/fs"
)

//go:embed dist/index.html dist/assets/*
var compiled embed.FS

func Files() fs.FS {
	assets, err := fs.Sub(compiled, "dist")
	if err != nil {
		panic(err)
	}
	return assets
}
