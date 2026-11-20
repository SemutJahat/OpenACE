// Package web embeds the built UI (web/dist) into the binary.
package web

import (
	"embed"
	"io/fs"
)

// web/dist/.gitkeep is committed so the embed pattern always matches, even
// on a fresh clone before `npm run build`. all: also embeds dotfiles.
//
//go:embed all:dist
var embedded embed.FS

// Dist is the UI's files, rooted at dist/.
var Dist fs.FS

func init() {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	Dist = sub
}
