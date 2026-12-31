package app

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"
)

// uiFont is the interface's font. Code keeps the system's monospace, and
// scripts the font has no letters for fall back to the system's fonts.
const uiFont = "Host Grotesk"

//go:embed fonts/HostGrotesk.ttf
var hostGrotesk []byte

//go:embed fonts/HostGrotesk-Italic.ttf
var hostGroteskItalic []byte

func registerFonts() {
	for _, data := range [][]byte{hostGrotesk, hostGroteskItalic} {
		if err := ui.RegisterFont(data, uiFont); err != nil {
			log.Printf("registering %s: %v", uiFont, err)
		}
	}
}
