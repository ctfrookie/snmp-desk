package desktopassets

import "embed"

//go:embed all:assets
var files embed.FS

func FS() embed.FS { return files }
