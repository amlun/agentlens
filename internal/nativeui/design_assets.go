package nativeui

import (
	"github.com/amlun/agentlens/assets"
	"github.com/egoist/mygo/ui"
	"sync"
)

var (
	opticalBrandOnce         sync.Once
	opticalBrandSVG          *ui.SVG
	opticalIllustrationCache sync.Map
)

func brandMark(c *ui.Context, size float32) {
	opticalBrandOnce.Do(func() {
		data, err := assets.Visuals.ReadFile("brand/agentlens-mark.svg")
		if err == nil {
			opticalBrandSVG, _ = ui.ParseSVG(data)
		}
	})
	if opticalBrandSVG != nil {
		ui.Icon(c, opticalBrandSVG).Size(size, size).Shrink(0).TextColor(c.Theme().Accent)
	}
}

// Artwork is decorative, never a data chart or a safety/status indication.
// The high-contrast variant is a small simple brand glyph; text remains visible.
func designIllustration(c *ui.Context, name string, width float32) {
	if c.Preferences().HighContrast {
		brandMark(c, min(width, 32))
		return
	}
	if c.Theme().Dark {
		name += "-dark"
	}
	var source *ui.Bitmap
	if cached, ok := opticalIllustrationCache.Load(name); ok {
		source, _ = cached.(*ui.Bitmap)
	} else {
		data, err := assets.Visuals.ReadFile("illustrations/" + name + ".png")
		if err != nil {
			return
		}
		decoded, err := ui.DecodeBitmapScaled(data, 640)
		if err != nil {
			return
		}
		stored, _ := opticalIllustrationCache.LoadOrStore(name, decoded)
		source, _ = stored.(*ui.Bitmap)
	}
	if source != nil {
		ui.Image(c, source).Width(width).Height(width * 2 / 3).MaxWidth(width).Shrink(1).Radius(14)
	}
}
