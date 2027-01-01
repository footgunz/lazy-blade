//go:build linux

package watcher

import (
	"log"
	"sync"
	"time"

	"github.com/footgunz/lazy-blade/internal/config"
	"github.com/footgunz/lazy-blade/internal/hid"
	"github.com/footgunz/lazy-blade/internal/keymap"
)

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
		pollInterval    = 500 * time.Millisecond
		refreshInterval = 4 * time.Second
	)

	lastRes, err := w.ApplyActive()
	if err != nil {
		log.Printf("initial apply error: %v", err)
	}
	lastApply := time.Now()
	wasAsleep := !lastRes.BacklightAwake

	// Track wall-clock vs monotonic delta to detect suspend/resume without D-Bus.
	lastWall := time.Now().Round(0)
	lastMono := time.Now()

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
			now := time.Now()
			wallJump := now.Round(0).Sub(lastWall) - now.Sub(lastMono)
			lastWall = now.Round(0)
			lastMono = now
			if wallJump > 3*time.Second || wallJump < -3*time.Second {
				w.TriggerWake()
				continue
			}

			cfg := w.store.Get()
			if cfg.RefreshMode == config.RefreshAlways {
				if time.Since(lastApply) >= refreshInterval {
					doApply("always-refresh")
				}
				continue
			}

			// Smart mode on Linux: probe EC awake state when backlight was asleep,
			// and immediately repaint on asleep -> awake transition.
			if wasAsleep {
				if awake, err := w.ctrl.IsBacklightAwake(); err == nil && awake {
					doApply("backlight-wake")
				}
				continue
			}

			if time.Since(lastApply) >= refreshInterval {
				doApply("active-refresh")
			}
		}
	}
}
