// Package frontend embeds the built Svelte client and its English messages.
package frontend

import (
	"embed"
	"io/fs"
)

// dist/.gitkeep is tracked so the pattern matches before the client is built.
//
//go:embed all:dist
var dist embed.FS

//go:embed messages/en.json
var englishMessages []byte

// Client returns the files `pnpm build` writes to dist/client.
func Client() (fs.FS, error) {
	return fs.Sub(dist, "dist/client")
}

// EnglishMessages returns the client's English message catalogue in inlang message format.
func EnglishMessages() []byte {
	return englishMessages
}
