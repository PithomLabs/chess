// Package web embeds the browser assets into the executable.
package web

import "embed"

// FS holds the static frontend files.
//
//go:embed index.html css js vendor
var FS embed.FS
