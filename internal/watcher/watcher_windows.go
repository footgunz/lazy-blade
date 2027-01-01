//go:build windows

package watcher

import (
	"log"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/footgunz/lazy-blade/internal/config"
	"github.com/footgunz/lazy-blade/internal/hid"
	"github.com/footgunz/lazy-blade/internal/keymap"
)

var (
	modUser32            = syscall.NewLazyDLL("user32.dll")
	modKernel32          = syscall.NewLazyDLL("kernel32.dll")
	procGetLastInputInfo = modUser32.NewProc("GetLastInputInfo")
	procGetTickCount     = modKernel32.NewProc("GetTickCount")
)

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

func idleDuration() time.Duration {
	var lii lastInputInfo
	lii.cbSize = uint32(unsafe.Sizeof(lii))
	r1, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if r1 == 0 {
		return 0
	}
	nowTick, _, _ := procGetTickCount.Call()
	diffMs := uint32(nowTick) - lii.dwTime
	return time.Duration(diffMs) * time.Millisecond
}

type Watcher struct {
	ctrl  *hid.Controller
	store *config.Store

	stopCh   chan struct{}
	applyCh  chan struct{}
	wakeCh   chan struct{}
	stopOnce sync.Once
}

func New(ctrl *hid.Controller, store *config.Store) *Watcher {
	return &Watcher{
		ctrl:    ctrl,
		store:   store,
		stopCh:  make(chan struct{}),
		applyCh: make(chan struct{}, 1),
		wakeCh:  make(chan struct{}, 1),
	}
}

func (w *Watcher) ApplyActive() (hid.ApplyResult, error) {
	prof := w.store.ActiveProfile()
	mat := keymap.BuildMatrix(prof.BaseColor, prof.Keys)
	level := hid.PercentToLevel(prof.Brightness)
	return w.ctrl.Apply(mat, level, prof.LogoOn)
}

func (w *Watcher) TriggerApply() {
	select {
	case w.applyCh <- struct{}{}:
	default:
	}
}

func (w *Watcher) TriggerWake() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *Watcher) Start() {
	go w.loop()
}

func (w *Watcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
}

func (w *Watcher) loop() {
	const (
		pollInterval    = 250 * time.Millisecond
		refreshInterval = 4 * time.Second
		smartIdleCutoff = 48 * time.Second
		wakeReturnIdle  = 12 * time.Second
	)

	// Initial apply on startup
	lastRes, err := w.ApplyActive()
	if err != nil {
		log.Printf("initial apply error: %v", err)
	}
	lastApply := time.Now()
	wasIdle := false
	wasAsleep := !lastRes.BacklightAwake

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	doApply := func(reason string) {
		res, err := w.ApplyActive()
		if err != nil {
			log.Printf("apply (%s) error: %v", reason, err)
			return
		}
		lastApply = time.Now()
		wasAsleep = !res.BacklightAwake
	}

	for {
		select {
		case <-w.stopCh:
			return

		case <-w.applyCh:
			doApply("manual/config")

		case <-w.wakeCh:
			// System resumed from sleep/hibernation: USB controller may take ~1s to settle.
			doApply("power-resume-0")
			go func() {
				for _, d := range []time.Duration{500 * time.Millisecond, 1800 * time.Millisecond} {
					select {
					case <-w.stopCh:
						return
					case <-time.After(d):
						w.TriggerApply()
					}
				}
			}()

		case <-ticker.C:
			cfg := w.store.Get()
			idle := idleDuration()

			// Detect user returning from idle (e.g. first keystroke after backlight turned off)
			if idle >= wakeReturnIdle {
				wasIdle = true
			} else if wasIdle || wasAsleep {
				wasIdle = false
				wasAsleep = false
				doApply("input-wake")
				// Follow-up repaint 300ms later in case EC just finished waking LEDs
				go func() {
					select {
					case <-w.stopCh:
						return
					case <-time.After(300 * time.Millisecond):
						w.TriggerApply()
					}
				}()
				continue
			}

			if time.Since(lastApply) < refreshInterval {
				continue
			}

			if cfg.RefreshMode == config.RefreshAlways {
				doApply("always-refresh")
				continue
			}

			// Smart mode: refresh while user is actively using the laptop,
			// but stop once idle >= 48s so the laptop backlight can still sleep to save battery.
			if idle < smartIdleCutoff {
				doApply("active-refresh")
			}
		}
	}
}
