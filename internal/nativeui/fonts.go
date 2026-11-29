package nativeui

import (
	"log"

	"github.com/amlun/agentlens/assets"
	"github.com/egoist/mygo/ui"
)

const workbenchUIFontFamily = "Noto Sans SC"

func init() {
	data, err := assets.Visuals.ReadFile("fonts/NotoSansSC-Regular.ttf")
	if err != nil {
		log.Printf("agentlens: read bundled UI font: %v", err)
		return
	}
	if err := ui.RegisterFont(data, workbenchUIFontFamily); err != nil {
		log.Printf("agentlens: register bundled UI font: %v", err)
	}
}
