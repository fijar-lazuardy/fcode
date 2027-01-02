// Command desktop is the Lokal desktop client: a native window onto one or
// more paired Lokal servers.
//
//	go tool mygo dev
package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/app"
	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
)

// windowCorners are those of the app's own boxes. GTK's themes round more, and
// some desktops' only the top ones.
const windowCorners = `
window.csd { border-radius: 4px; }
window.csd.maximized, window.csd.fullscreen, window.csd.tiled { border-radius: 0; }
`

func main() {
	// The client holds little; collect sooner than Go would, unless told not to.
	// The limit stays well above a busy heap: near it, collections run without
	// pause and formulas miss their second.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(256 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(75)
	}
	// A second launch, as a clicked lokal:// (or legacy fcode://) link starts
	// on Linux, hands its URL to OnOpenURL here.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if appData, err := mygo.App.Path(mygo.PathAppData); err != nil {
		log.Printf("legacy config migration skipped: %v", err)
	} else if migrated, err := migrateLegacyConfig(appData, mygo.App.Name()); err != nil {
		log.Printf("legacy config migration failed: %v", err)
	} else if migrated {
		log.Printf("migrated legacy config into %s", filepath.Join(appData, mygo.App.Name()))
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	host, _ := os.Hostname()
	var win *mygo.Window
	// macOS keeps its own window buttons, over the top of the sidebar.
	var controls *app.WindowControls
	if runtime.GOOS != "darwin" {
		controls = &app.WindowControls{
			Minimize:       func() { win.Minimize() },
			ToggleMaximize: func() { win.ToggleMaximize() },
			Close:          func() { win.Close() },
		}
	}
	a := app.New(app.Options{
		Version:   mygo.App.Version(),
		Store:     auth.NewStore(filepath.Join(dir, "credentials.json")),
		Device:    auth.Device{Label: host, OS: osName()},
		HTTP:      http.DefaultClient,
		PrefsPath: filepath.Join(dir, "settings.json"),
		DraftsDir: filepath.Join(dir, "drafts"),
		SetTheme:  func(theme string) { mygo.Theme.SetSource(mygo.ThemeSource(theme)) },
		Notify:    notify,
		Focused:   func() bool { return win != nil && win.IsFocused() },
		SetBadge:  mygo.App.SetBadgeCount,
		SetTitle: func(t string) {
			if win != nil {
				win.SetTitle(t)
			}
		},
		Controls: controls,
		PickFiles: func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:   win,
				Title:    "Attach files",
				Multiple: true,
			})
		},
		SaveFile: func(name string) (string, error) {
			if dir, err := mygo.App.Path(mygo.PathDownloads); err == nil {
				name = filepath.Join(dir, name)
			}
			return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: "Save image", DefaultPath: name})
		},
	})
	present := func() {
		if win == nil || win.IsDestroyed() {
			return
		}
		if mygo.App.IsHidden() {
			mygo.App.Show()
		}
		win.Restore()
		win.Focus()
	}
	mygo.App.OnNotificationClick(func(id string) {
		mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
		a.OpenNotification(id)
		present()
	})
	mygo.App.OnOpenURL(func(link string) {
		a.OpenLink(link)
		present()
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		present()
	})
	if err := mygo.Theme.SetGTKCSS(windowCorners); err != nil {
		log.Printf("window corners: %v", err)
	}
	mygo.App.WhenReady(func() {
		var menu *mygo.Menu
		setMenu := func() {
			menu = appMenu(a)
			setThreadMenuEnabled(menu, a.HasOpenThread())
			mygo.App.SetMenu(menu)
		}
		setMenu()
		a.SetThreadMenuEnabled(func(on bool) { setThreadMenuEnabled(menu, on) })
		// On Linux, MenuItem.SetAccelerator leaves the window's old key in place.
		a.OnShortcutsChanged(setMenu)
		mygo.App.OnDidBecomeActive(mygo.ClearNotifications)
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Lokal",
			StateKey:  "main", // reopens where it was closed
			Width:     1100,
			Height:    760,
			MinWidth:  480,
			MinHeight: 360,
			// Linux keeps the bar out of sight until Alt; its accelerators still work.
			AutoHideMenuBar:   true,
			TitleBarStyle:     mygo.TitleBarHidden,
			TitleBarHeight:    app.TitleBarHeight,
			HideWindowButtons: controls != nil,
			Content:           ui.View(a.View),
		})
		if err := a.Start(win); err != nil {
			log.Printf("loading paired servers: %v", err)
		}
		state := func() { win.Update(func() { a.SetWindowState(win.IsMaximized(), win.IsFocused()) }) }
		win.OnMaximize(state)
		win.OnUnmaximize(state)
		win.OnFocus(state)
		win.OnBlur(state)
		state()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.Stop() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// notify shows a notification off the main thread: on macOS, Show waits for
// the first permission prompt.
func notify(n app.Notification) {
	go func() {
		note := mygo.NewNotification(mygo.NotificationOptions{
			ID:       n.ID,
			Group:    n.Group,
			Title:    n.Title,
			Subtitle: n.Subtitle,
			Body:     n.Body,
		})
		note.OnClick(note.Close)
		if err := note.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			log.Printf("notification: %v", err)
		}
	}()
}

func appMenu(a *app.App) *mygo.Menu {
	item := func(label string, cmd app.Command) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: a.Accelerator(cmd), Click: func(*mygo.MenuItem, *mygo.Window) { a.RunCommand(cmd) }}
	}
	threadItem := func(id, label string, cmd app.Command) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: label, Accelerator: a.Accelerator(cmd), Click: func(*mygo.MenuItem, *mygo.Window) { a.RunCommand(cmd) }}
	}
	// The macOS-only roles are left out on Linux, leaving Settings and Quit.
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Lokal", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			mygo.Separator(),
			item("Settings…", app.CmdSettings),
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: "File", Submenu: []*mygo.MenuItem{
			item("New Thread", app.CmdNewThread),
			item("Command Palette…", app.CmdPalette),
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		// The zoom roles would do nothing here: they are for web pages.
		{Label: "View", Submenu: []*mygo.MenuItem{
			item("Show or Hide Sidebar", app.CmdToggleSidebar),
			mygo.Separator(),
			item("Zoom In", app.CmdZoomIn),
			item("Zoom Out", app.CmdZoomOut),
			item("Actual Size", app.CmdZoomReset),
		}},
		{Label: "Thread", Submenu: []*mygo.MenuItem{
			item("Focus Message Box", app.CmdFocusComposer),
			item("Stash Message", app.CmdStash),
			threadItem("thread-find", "Find in Thread…", app.CmdFind),
			threadItem("thread-find-file", "Find File…", app.CmdFindFile),
			threadItem("thread-search-files", "Search in Files…", app.CmdSearchFiles),
			item("Stop Turn", app.CmdStop),
			mygo.Separator(),
			item("Back", app.CmdBack),
			item("Forward", app.CmdForward),
			item("Next Thread", app.CmdNextThread),
			item("Previous Thread", app.CmdPrevThread),
			item("Next Thread That Needs You", app.CmdNextWaiting),
			item("Select Threads", app.CmdSelectThreads),
			mygo.Separator(),
			// Greyed while no thread is open; the click also no-ops.
			threadItem("thread-rename", "Rename Thread…", app.CmdRenameThread),
			threadItem("thread-copy", "Copy Link", app.CmdCopyReference),
			threadItem("thread-pin", "Pin or Unpin Thread", app.CmdPinThread),
			threadItem("thread-archive", "Archive or Unarchive Thread", app.CmdArchiveThread),
			mygo.Separator(),
			item("Show changes panel", app.CmdToggleChangesPanel),
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

// setThreadMenuEnabled greys the Thread actions in or out, as the view
// reports whether a thread is open.
func setThreadMenuEnabled(m *mygo.Menu, on bool) {
	for _, id := range []string{"thread-find", "thread-find-file", "thread-search-files", "thread-rename", "thread-copy", "thread-pin", "thread-archive"} {
		if it := m.ItemByID(id); it != nil {
			it.SetEnabled(on)
		}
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
