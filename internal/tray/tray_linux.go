//go:build linux

package tray

import (
	"os/exec"
	"sync"

	"github.com/footgunz/lazy-blade/internal/config"
)

type Callbacks struct {
	OnEditLighting  func()
	OnSelectProfile func(profileID string)
	OnToggleLogo    func()
	OnReapply       func()
	OnToggleAuto    func()
	OnPowerResume   func()
	OnQuit          func()
	GetConfig       func() config.Config
	IsAutostartOn   func() bool
}

// App runs headless on Linux (suitable for systemd --user or background daemon)
// until Quit() is called via SIGINT/SIGTERM.
type App struct {
	quitCh   chan struct{}
	quitOnce sync.Once
}

func New(_ Callbacks) *App {
	return &App{
		quitCh: make(chan struct{}),
	}
}

func (a *App) Run() error {
	<-a.quitCh
	return nil
}

func (a *App) Quit() {
	a.quitOnce.Do(func() {
		close(a.quitCh)
	})
}

// OpenBrowserApp launches the local web UI in a chromeless Chromium/Chrome/Edge
// --app window if available, falling back to xdg-open.
func OpenBrowserApp(url string) error {
	candidates := []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"brave-browser",
		"microsoft-edge",
	}
	for _, bin := range candidates {
		if path, err := exec.LookPath(bin); err == nil {
			cmd := exec.Command(path, "--app="+url, "--window-size=1180,800")
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}
	return exec.Command("xdg-open", url).Start()
}
