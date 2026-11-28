// Command desktop is the fcode desktop client: a native window onto one or
// more paired fcode servers.
//
//	go tool mygo dev
package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/app"
	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
)

func main() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	host, _ := os.Hostname()
	a := app.New(app.Options{
		Store:     auth.NewStore(filepath.Join(dir, "credentials.json")),
		Device:    auth.Device{Label: host, OS: osName()},
		HTTP:      http.DefaultClient,
		PrefsPath: filepath.Join(dir, "settings.json"),
		SetTheme:  func(theme string) { mygo.Theme.SetSource(mygo.ThemeSource(theme)) },
	})
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "fcode",
			Width:     1100,
			Height:    760,
			MinWidth:  480,
			MinHeight: 360,
			Content:   ui.View(a.View),
		})
		if err := a.Start(win); err != nil {
			log.Printf("loading paired servers: %v", err)
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.Stop() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	}
	return runtime.GOOS
}
