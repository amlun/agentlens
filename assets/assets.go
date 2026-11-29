// Package assets contains source-controlled visual assets. Nothing is fetched
// at runtime; local log contents never leave the computer to render artwork.
package assets

import "embed"

//go:embed brand/*.svg illustrations fonts
var Visuals embed.FS
