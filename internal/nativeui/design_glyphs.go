package nativeui

import (
	"fmt"
	"strings"

	"github.com/amlun/agentlens/assets/icons"
	"github.com/egoist/mygo/ui"
)

// The glyphs are instrument faces, not safety badges: 24-unit geometry,
// 1.6-unit rounded strokes, and an optional 15% currentColor tint. Parse both
// normal and high-contrast faces once, outside the immediate-mode view.
var designGlyphs, designContrastGlyphs = parseDesignGlyphs()

func parseDesignGlyphs() (map[string]*ui.SVG, map[string]*ui.SVG) {
	entries, err := icons.Sources.ReadDir(".")
	if err != nil {
		panic(fmt.Sprintf("nativeui: read embedded glyphs: %v", err))
	}
	regular := make(map[string]*ui.SVG, len(entries))
	contrast := make(map[string]*ui.SVG, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".svg") {
			continue
		}
		data, err := icons.Sources.ReadFile(entry.Name())
		if err != nil {
			panic(fmt.Sprintf("nativeui: read glyph %q: %v", entry.Name(), err))
		}
		name := strings.TrimSuffix(entry.Name(), ".svg")
		regular[name] = ui.MustParseSVG(data)
		// Decoration is optional; the opaque structural strokes and evidence
		// dots remain intact. Do not reparse when OS preferences change.
		plain := strings.ReplaceAll(string(data), `fill-opacity=".15"`, `fill-opacity="0"`)
		contrast[name] = ui.MustParseSVG([]byte(plain))
	}
	return regular, contrast
}

func designGlyphSource(name string) *ui.SVG {
	// Existing toolbar wording can migrate without duplicating vector sources.
	switch name {
	case "lens":
		name = "overview"
	case "folder":
		name = "files"
	}
	if glyph := designGlyphs[name]; glyph != nil {
		return glyph
	}
	return designGlyphs["info"]
}

// designGlyph builds a native, theme-tinted vector with a fixed footprint.
// Callers supply their own stable c.Key when the surrounding control needs one.
// Glyphs themselves are static and never request animation frames.
func designGlyph(c *ui.Context, name string, size float32, color ui.Color) ui.Element {
	return designGlyphElement(c, designGlyphSource(name), size, color)
}

func designGlyphElement(c *ui.Context, source *ui.SVG, size float32, color ui.Color) ui.Element {
	if c.Preferences().HighContrast {
		for name, regular := range designGlyphs {
			if regular == source {
				source = designContrastGlyphs[name]
				break
			}
		}
	}
	return ui.Icon(c, source).Size(size, size).Shrink(0).TextColor(color)
}
