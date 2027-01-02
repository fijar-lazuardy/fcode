package app

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"
)

// uiFont is the interface's font and monoFont that of code, commands, paths
// and shortcuts. Scripts they have no letters for fall back to the system's.
const (
	uiFont   = "Host Grotesk"
	monoFont = "Geist Mono"
)

//go:embed fonts/HostGrotesk.ttf
var hostGrotesk []byte

//go:embed fonts/HostGrotesk-Italic.ttf
var hostGroteskItalic []byte

//go:embed fonts/GeistMono.ttf
var geistMono []byte

func registerFonts() {
	for _, data := range [][]byte{hostGrotesk, hostGroteskItalic} {
		if err := ui.RegisterFont(data, uiFont); err != nil {
			log.Printf("registering %s: %v", uiFont, err)
		}
	}
	if err := ui.RegisterFont(geistMono, monoFont); err != nil {
		log.Printf("registering %s: %v", monoFont, err)
	}
}
