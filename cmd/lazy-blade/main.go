//go:build windows

package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/footgunz/lazy-blade/internal/config"
	"github.com/footgunz/lazy-blade/internal/fanctrl"
	"github.com/footgunz/lazy-blade/internal/hid"
	"github.com/footgunz/lazy-blade/internal/keymap"
	"github.com/footgunz/lazy-blade/internal/sensors"
	"github.com/footgunz/lazy-blade/internal/tray"
	"github.com/footgunz/lazy-blade/internal/watcher"
	"github.com/footgunz/lazy-blade/internal/webui"
)

var version = "dev"

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = modKernel32.NewProc("CreateMutexW")
)

const errAlreadyExists = syscall.Errno(183)

func acquireSingleInstance() (syscall.Handle, bool) {
	name, _ := syscall.UTF16PtrFromString(`Local\LazyBladeSingleInstance`)
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return 0, true
	}
	if err == errAlreadyExists {
		return syscall.Handle(h), false
	}
	return syscall.Handle(h), true
}

func usage() {
	fmt.Print(`lazy-blade — lightweight Razer Blade 14 (RZ09-0370) keyboard & lid logo controller

Usage:
  lazy-blade [--config path]              Run system tray daemon + wake & fan watchers
  lazy-blade ui [--port 0] [--no-tray]    Open visual Blade 14 lighting & fan editor
  lazy-blade apply [profile]              Apply active or named lighting profile once
  lazy-blade brightness <0-100>           Set keyboard brightness (%) and save
  lazy-blade logo <on|off>                Set lid logo state and save
  lazy-blade fan <auto|curve|3300-5400>   Set fan mode or manual RPM (3300..5400)
  lazy-blade perf <balanced|custom> [--cpu low|med|high|boost] [--gpu low|med|high]
  lazy-blade status                       Show live hardware, fan, GPU temp & config status
  lazy-blade autostart <on|off>           Enable or disable Windows login autostart
  lazy-blade profiles                     List saved lighting profiles
  lazy-blade version                      Show build version
`)
}

func main() {
	log.SetFlags(log.Ltime | log.Lshortfile)

	cfgPath := ""
	args := os.Args[1:]

	// Support leading --config / -config flag before subcommand
	if len(args) >= 2 && (args[0] == "--config" || args[0] == "-config") {
		cfgPath = args[1]
		args = args[2:]
	}

	store, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	ctrl := hid.NewController()

	if len(args) == 0 {
		runTray(ctrl, store, false, 0)
		return
	}

	cmd := strings.ToLower(args[0])
	subArgs := args[1:]

	switch cmd {
	case "help", "-h", "--help":
		usage()

	case "version", "-v", "--version":
		fmt.Printf("lazy-blade %s\n", version)

	case "ui":
		fs := flag.NewFlagSet("ui", flag.ExitOnError)
		port := fs.Int("port", 0, "TCP port on 127.0.0.1 (0 = ephemeral)")
		noTray := fs.Bool("no-tray", false, "Run foreground web UI without system tray")
		_ = fs.Parse(subArgs)
		if *noTray {
			runForegroundUI(ctrl, store, *port)
		} else {
			runTray(ctrl, store, true, *port)
		}

	case "apply":
		var prof config.Profile
		if len(subArgs) > 0 {
			p, ok := store.FindProfile(strings.Join(subArgs, " "))
			if !ok {
				log.Fatalf("profile %q not found", strings.Join(subArgs, " "))
			}
			_, _ = store.Update(func(c *config.Config) error {
				c.ActiveProfileID = p.ID
				return nil
			})
			prof = p
		} else {
			prof = store.ActiveProfile()
		}
		mat := keymap.BuildMatrix(prof.BaseColor, prof.Keys)
		res, err := ctrl.Apply(mat, hid.PercentToLevel(prof.Brightness), prof.LogoOn)
		if err != nil {
			log.Fatalf("apply failed: %v", err)
		}
		fmt.Printf("Applied %q (brightness=%d%%, logo=%v, backlightAwake=%v)\n",
			prof.Name, prof.Brightness, prof.LogoOn, res.BacklightAwake)

	case "brightness":
		if len(subArgs) != 1 {
			log.Fatalf("usage: lazy-blade brightness <0-100>")
		}
		pct, err := strconv.Atoi(subArgs[0])
		if err != nil || pct < 0 || pct > 100 {
			log.Fatalf("brightness must be an integer 0..100")
		}
		_, err = store.Update(func(c *config.Config) error {
			for i := range c.Profiles {
				if c.Profiles[i].ID == c.ActiveProfileID {
					c.Profiles[i].Brightness = pct
					return nil
				}
			}
			return nil
		})
		if err != nil {
			log.Fatalf("save config: %v", err)
		}
		prof := store.ActiveProfile()
		mat := keymap.BuildMatrix(prof.BaseColor, prof.Keys)
		res, err := ctrl.Apply(mat, hid.PercentToLevel(pct), prof.LogoOn)
		if err != nil {
			log.Fatalf("apply failed: %v", err)
		}
		fmt.Printf("Brightness set to %d%% (awake=%v)\n", pct, res.BacklightAwake)

	case "logo":
		if len(subArgs) != 1 {
			log.Fatalf("usage: lazy-blade logo <on|off>")
		}
		var on bool
		switch strings.ToLower(subArgs[0]) {
		case "on", "1", "true", "static":
			on = true
		case "off", "0", "false":
			on = false
		default:
			log.Fatalf("usage: lazy-blade logo <on|off>")
		}
		_, err := store.Update(func(c *config.Config) error {
			for i := range c.Profiles {
				if c.Profiles[i].ID == c.ActiveProfileID {
					c.Profiles[i].LogoOn = on
					return nil
				}
			}
			return nil
		})
		if err != nil {
			log.Fatalf("save config: %v", err)
		}
		if err := ctrl.SetLogo(on); err != nil {
			log.Fatalf("set logo failed: %v", err)
		}
		fmt.Printf("Lid logo set to %s\n", map[bool]string{true: "ON", false: "OFF"}[on])

	case "fan":
		if len(subArgs) != 1 {
			log.Fatalf("usage: lazy-blade fan <auto|curve|3300-5400>")
		}
		arg := strings.ToLower(subArgs[0])
		switch arg {
		case "auto":
			_, err := store.Update(func(c *config.Config) error {
				c.Perf.FanMode = config.FanAuto
				return nil
			})
			if err != nil {
				log.Fatalf("save config: %v", err)
			}
			if err := ctrl.SetBalancedAuto(); err != nil {
				log.Fatalf("set auto fan failed: %v", err)
			}
			fmt.Println("Fan set to Hardware Auto (Balanced)")
		case "curve":
			_, err := store.Update(func(c *config.Config) error {
				c.Perf.PerfMode = config.PerfBalanced
				c.Perf.FanMode = config.FanCurve
				return nil
			})
			if err != nil {
				log.Fatalf("save config: %v", err)
			}
			fmt.Println("Fan mode saved as GPU Temp Curve (active while lazy-blade tray daemon runs)")
		default:
			rpm, err := strconv.Atoi(arg)
			if err != nil || rpm < hid.MinFanRPM || rpm > hid.MaxFanRPM {
				log.Fatalf("RPM must be between %d and %d (or 'auto' / 'curve')", hid.MinFanRPM, hid.MaxFanRPM)
			}
			clamped := hid.ClampRPM(rpm)
			_, err = store.Update(func(c *config.Config) error {
				c.Perf.PerfMode = config.PerfBalanced
				c.Perf.FanMode = config.FanManual
				c.Perf.ManualRPM = clamped
				return nil
			})
			if err != nil {
				log.Fatalf("save config: %v", err)
			}
			actual, err := ctrl.SetBalancedManualRPM(clamped)
			if err != nil {
				log.Fatalf("set manual RPM failed: %v", err)
			}
			fmt.Printf("Fan set to Manual %d RPM (Balanced)\n", actual)
		}

	case "perf":
		if len(subArgs) < 1 {
			log.Fatalf("usage: lazy-blade perf <balanced|custom> [--cpu low|med|high|boost] [--gpu low|med|high]")
		}
		mode := strings.ToLower(subArgs[0])
		fs := flag.NewFlagSet("perf", flag.ExitOnError)
		cpuStr := fs.String("cpu", "", "CPU boost: low, med, high, boost")
		gpuStr := fs.String("gpu", "", "GPU boost: low, med, high")
		_ = fs.Parse(subArgs[1:])

		cfg, err := store.Update(func(c *config.Config) error {
			switch mode {
			case "balanced":
				c.Perf.PerfMode = config.PerfBalanced
			case "custom":
				c.Perf.PerfMode = config.PerfCustom
				c.Perf.FanMode = config.FanAuto
			default:
				return fmt.Errorf("mode must be 'balanced' or 'custom'")
			}
			if *cpuStr != "" {
				c.Perf.CPUBoost = parseBoost(*cpuStr, true)
			}
			if *gpuStr != "" {
				c.Perf.GPUBoost = parseBoost(*gpuStr, false)
			}
			return nil
		})
		if err != nil {
			log.Fatalf("perf update failed: %v", err)
		}
		if cfg.Perf.PerfMode == config.PerfCustom {
			if err := ctrl.SetCustomBoost(uint8(cfg.Perf.CPUBoost), uint8(cfg.Perf.GPUBoost)); err != nil {
				log.Fatalf("set custom boost failed: %v", err)
			}
			fmt.Printf("Performance set to Custom (CPU=%d, GPU=%d, Fan=Auto)\n", cfg.Perf.CPUBoost, cfg.Perf.GPUBoost)
		} else {
			if err := ctrl.SetBalancedAuto(); err != nil {
				log.Fatalf("set balanced failed: %v", err)
			}
			fmt.Println("Performance set to Balanced (Fan=Auto)")
		}

	case "status":
		st, err := ctrl.QueryStatus()
		if err != nil {
			log.Fatalf("query status failed: %v", err)
		}
		pst, _ := ctrl.QueryPerfStatus()
		sr := sensors.NewReader()
		rd := sr.Read()
		sr.Close()

		prof := store.ActiveProfile()
		cfg := store.Get()
		fmt.Printf("Device       : %s\n", st.DevicePath)
		fmt.Printf("Device Mode  : 0x%02X\n", st.DeviceMode)
		fmt.Printf("Backlight    : awake=%v brightness=%d%% (raw 0x%02X, status 0x%02X)\n",
			st.BacklightAwake, st.BrightnessPct, st.Brightness, st.BrightnessStatus)
		fmt.Printf("Lid Logo     : on=%v (effect 0x%02X)\n", st.LogoOn, st.LogoEffect)
		fmt.Printf("EC Perf/Fan  : mode=%s fanManual=%v targetRPM=%d (bounds %d-%d) cpuBoost=%d gpuBoost=%d\n",
			map[uint8]string{0: "Balanced", 4: "Custom"}[pst.PerfMode],
			pst.FanManual, pst.FanRPM, pst.MinRPM, pst.MaxRPM, pst.CPUBoost, pst.GPUBoost)
		if rd.GPUAvailable {
			fmt.Printf("NVIDIA GPU   : %d C | %.1f W | %d%% util\n", rd.GPUTempC, rd.GPUPowerW, rd.GPUUtilPct)
		} else {
			fmt.Printf("NVIDIA GPU   : unavailable (asleep or no NVML)\n")
		}
		fmt.Printf("Active Prof  : %s (%s) — base=%s, overrides=%d\n",
			prof.Name, prof.ID, prof.BaseColor, len(prof.Keys))
		fmt.Printf("Refresh Mode : %s | Fan Policy: %s\n", cfg.RefreshMode, cfg.Perf.FanMode)
		fmt.Printf("Autostart    : %v\n", config.IsAutostartEnabled())
		fmt.Printf("Config File  : %s\n", store.Path())

	case "profiles":
		cfg := store.Get()
		for _, p := range cfg.Profiles {
			mark := " "
			if p.ID == cfg.ActiveProfileID {
				mark = "*"
			}
			fmt.Printf("%s %-16s %-22s base=%s bri=%3d%% logo=%-3s overrides=%d\n",
				mark, p.ID, p.Name, p.BaseColor, p.Brightness,
				map[bool]string{true: "on", false: "off"}[p.LogoOn], len(p.Keys))
		}

	case "autostart":
		if len(subArgs) != 1 {
			fmt.Printf("Autostart: %v\n", config.IsAutostartEnabled())
			return
		}
		enable := strings.ToLower(subArgs[0]) == "on" || subArgs[0] == "true" || subArgs[0] == "1"
		if err := config.SetAutostart(enable); err != nil {
			log.Fatalf("autostart failed: %v", err)
		}
		fmt.Printf("Autostart set to %v\n", enable)

	default:
		fmt.Fprintf(os.Stderr, "Unknown command %q\n\n", cmd)
		usage()
		os.Exit(1)
	}
}

func parseBoost(s string, isCPU bool) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "0", "low":
		return 0
	case "1", "med", "medium":
		return 1
	case "2", "high":
		return 2
	case "3", "boost":
		if isCPU {
			return 3
		}
		return 2
	default:
		log.Fatalf("invalid boost level %q", s)
		return 1
	}
}

func runForegroundUI(ctrl *hid.Controller, store *config.Store, port int) {
	w := watcher.New(ctrl, store)
	w.Start()
	defer w.Stop()

	fanMgr := fanctrl.New(ctrl, store)
	fanMgr.Start()
	defer fanMgr.Stop()

	ui := webui.New(ctrl, store, w, fanMgr)
	url, err := ui.EnsureStarted(port)
	if err != nil {
		log.Fatalf("start web UI: %v", err)
	}
	defer ui.Stop()

	fmt.Printf("lazy-blade editor running at %s (Press Ctrl+C to quit)\n", url)
	_ = tray.OpenBrowserApp(url)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
}

func runTray(ctrl *hid.Controller, store *config.Store, openUIImmediately bool, port int) {
	_, ok := acquireSingleInstance()
	if !ok {
		log.Println("lazy-blade is already running in the system tray.")
		return
	}

	w := watcher.New(ctrl, store)
	w.Start()
	defer w.Stop()

	fanMgr := fanctrl.New(ctrl, store)
	fanMgr.Start()
	defer fanMgr.Stop()

	ui := webui.New(ctrl, store, w, fanMgr)
	defer ui.Stop()

	openEditor := func() {
		url, err := ui.EnsureStarted(port)
		if err != nil {
			log.Printf("start web UI failed: %v", err)
			return
		}
		if err := tray.OpenBrowserApp(url); err != nil {
			log.Printf("open browser failed: %v", err)
		}
	}

	if openUIImmediately {
		go openEditor()
	}

	app := tray.New(tray.Callbacks{
		OnEditLighting: openEditor,
		OnSelectProfile: func(profileID string) {
			_, err := store.Update(func(c *config.Config) error {
				c.ActiveProfileID = profileID
				return nil
			})
			if err != nil {
				log.Printf("select profile error: %v", err)
				return
			}
			w.TriggerApply()
		},
		OnToggleLogo: func() {
			_, err := store.Update(func(c *config.Config) error {
				for i := range c.Profiles {
					if c.Profiles[i].ID == c.ActiveProfileID {
						c.Profiles[i].LogoOn = !c.Profiles[i].LogoOn
						return nil
					}
				}
				return nil
			})
			if err != nil {
				log.Printf("toggle logo error: %v", err)
				return
			}
			w.TriggerApply()
		},
		OnReapply: func() {
			w.TriggerApply()
		},
		OnToggleAuto: func() {
			cur := config.IsAutostartEnabled()
			if err := config.SetAutostart(!cur); err != nil {
				log.Printf("toggle autostart error: %v", err)
			}
		},
		OnPowerResume: func() {
			w.TriggerWake()
			fanMgr.TriggerWake()
		},
		OnQuit: func() {
			fanMgr.Stop()
			w.Stop()
			ui.Stop()
		},
		GetConfig:     store.Get,
		IsAutostartOn: config.IsAutostartEnabled,
	})

	// Clean Ctrl+C exit if launched from a console
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		app.Quit()
	}()

	if err := app.Run(); err != nil {
		log.Fatalf("tray error: %v", err)
	}
}
