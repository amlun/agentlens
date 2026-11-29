// Package icons owns the editable Optical Workbench vector sources.
// Keeping the embed beside the SVGs avoids duplicated assets in nativeui.
package icons

import "embed"

// Sources contains only self-contained, 24×24 native SVG glyphs.
//
//go:embed *.svg
var Sources embed.FS
