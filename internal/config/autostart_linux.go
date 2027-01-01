//go:build linux

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func desktopEntryPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "autostart", "lazy-blade.desktop")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "autostart", "lazy-blade.desktop")
}

func IsAutostartEnabled() bool {
	_, err := os.Stat(desktopEntryPath())
	return err == nil
}

func SetAutostart(enable bool) error {
	p := desktopEntryPath()
	if !enable {
		err := os.Remove(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=lazy-blade
Comment=Razer Blade 14 keyboard lighting and fan controller
Exec="%s"
Terminal=false
X-GNOME-Autostart-enabled=true
`, exePath)
	return os.WriteFile(p, []byte(entry), 0o644)
}
