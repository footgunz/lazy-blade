package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const (
	RefreshSmart  = "smart"
	RefreshAlways = "always"

	PerfBalanced = "balanced"
	PerfCustom   = "custom"

	FanAuto   = "auto"
	FanManual = "manual"
	FanCurve  = "curve"
)

type CurvePoint struct {
	TempC int `json:"tempC"`
	RPM   int `json:"rpm"`
}

type PerfConfig struct {
	PerfMode       string       `json:"perfMode"`       // "balanced" | "custom"
	CPUBoost       int          `json:"cpuBoost"`       // 0..3
	GPUBoost       int          `json:"gpuBoost"`       // 0..2
	FanMode        string       `json:"fanMode"`        // "auto" | "manual" | "curve"
	ManualRPM      int          `json:"manualRpm"`      // 3300..5400
	AutoBelowTempC int          `json:"autoBelowTempC"` // 0 = disabled; below this temp use hardware Auto
	FailSafeTempC  int          `json:"failSafeTempC"`  // 65..82 (default 78): force 5400 RPM max
	Curve          []CurvePoint `json:"curve"`
}

type Profile struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	BaseColor  string            `json:"baseColor"`
	Keys       map[string]string `json:"keys"`
	Brightness int               `json:"brightness"` // 0..100
	LogoOn     bool              `json:"logoOn"`
}

type Config struct {
	ActiveProfileID string     `json:"activeProfileId"`
	RefreshMode     string     `json:"refreshMode"` // "smart" or "always"
	Profiles        []Profile  `json:"profiles"`
	Perf            PerfConfig `json:"perf"`
}

type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func DefaultPath() string {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			home, _ := os.UserHomeDir()
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "lazy-blade", "config.json")
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "lazy-blade", "config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "lazy-blade", "config.json")
}

func DefaultPerfConfig() PerfConfig {
	return PerfConfig{
		PerfMode:       PerfBalanced,
		CPUBoost:       1, // Medium
		GPUBoost:       1, // Medium
		FanMode:        FanAuto,
		ManualRPM:      4300,
		AutoBelowTempC: 50,
		FailSafeTempC:  78,
		Curve: []CurvePoint{
			{TempC: 50, RPM: 3400},
			{TempC: 60, RPM: 4200},
			{TempC: 70, RPM: 4900},
			{TempC: 76, RPM: 5400},
		},
	}
}

func DefaultConfig() Config {
	return Config{
		ActiveProfileID: "default",
		RefreshMode:     RefreshSmart,
		Perf:            DefaultPerfConfig(),
		Profiles: []Profile{
			{
				ID:        "default",
				Name:      "Default (WASD)",
				BaseColor: "#000044",
				Keys: map[string]string{
					"w": "#00ffff",
					"a": "#00ffff",
					"s": "#00ffff",
					"d": "#00ffff",
				},
				Brightness: 60,
				LogoOn:     false,
			},
			{
				ID:         "warm-white",
				Name:       "Warm White",
				BaseColor:  "#ffe6c4",
				Keys:       map[string]string{},
				Brightness: 50,
				LogoOn:     false,
			},
			{
				ID:         "stealth",
				Name:       "Stealth (Off)",
				BaseColor:  "#000000",
				Keys:       map[string]string{},
				Brightness: 0,
				LogoOn:     false,
			},
		},
	}
}

func Load(path string) (*Store, error) {
	if path == "" {
		path = DefaultPath()
	}
	s := &Store{
		path: path,
		cfg:  DefaultConfig(),
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if saveErr := s.Save(); saveErr != nil {
				return s, saveErr
			}
			return s, nil
		}
		return nil, err
	}

	var parsed Config
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	normalize(&parsed)
	s.cfg = parsed
	return s, nil
}

func normalize(c *Config) {
	if len(c.Profiles) == 0 {
		*c = DefaultConfig()
		return
	}
	if c.RefreshMode != RefreshSmart && c.RefreshMode != RefreshAlways {
		c.RefreshMode = RefreshSmart
	}
	foundActive := false
	for i := range c.Profiles {
		p := &c.Profiles[i]
		if p.Keys == nil {
			p.Keys = map[string]string{}
		}
		if p.Brightness < 0 {
			p.Brightness = 0
		}
		if p.Brightness > 100 {
			p.Brightness = 100
		}
		if p.BaseColor == "" {
			p.BaseColor = "#000044"
		}
		if p.ID == c.ActiveProfileID {
			foundActive = true
		}
	}
	if !foundActive {
		c.ActiveProfileID = c.Profiles[0].ID
	}
	normalizePerf(&c.Perf)
}

func normalizePerf(p *PerfConfig) {
	if p.PerfMode != PerfBalanced && p.PerfMode != PerfCustom {
		p.PerfMode = PerfBalanced
	}
	if p.CPUBoost < 0 {
		p.CPUBoost = 0
	}
	if p.CPUBoost > 3 {
		p.CPUBoost = 3
	}
	if p.GPUBoost < 0 {
		p.GPUBoost = 0
	}
	if p.GPUBoost > 2 {
		p.GPUBoost = 2
	}
	if p.FanMode != FanAuto && p.FanMode != FanManual && p.FanMode != FanCurve {
		p.FanMode = FanAuto
	}
	if p.ManualRPM < 3300 {
		p.ManualRPM = 3300
	}
	if p.ManualRPM > 5400 {
		p.ManualRPM = 5400
	}
	p.ManualRPM = ((p.ManualRPM + 50) / 100) * 100
	if p.AutoBelowTempC < 0 {
		p.AutoBelowTempC = 0
	}
	if p.AutoBelowTempC > 75 {
		p.AutoBelowTempC = 75
	}
	if p.FailSafeTempC == 0 {
		p.FailSafeTempC = 78
	}
	if p.FailSafeTempC < 65 {
		p.FailSafeTempC = 65
	}
	if p.FailSafeTempC > 82 {
		p.FailSafeTempC = 82
	}
	if len(p.Curve) < 2 {
		p.Curve = DefaultPerfConfig().Curve
	}
	for i := range p.Curve {
		if p.Curve[i].TempC < 30 {
			p.Curve[i].TempC = 30
		}
		if p.Curve[i].TempC > 95 {
			p.Curve[i].TempC = 95
		}
		if p.Curve[i].RPM < 3300 {
			p.Curve[i].RPM = 3300
		}
		if p.Curve[i].RPM > 5400 {
			p.Curve[i].RPM = 5400
		}
		p.Curve[i].RPM = ((p.Curve[i].RPM + 50) / 100) * 100
	}
	sort.Slice(p.Curve, func(i, j int) bool {
		return p.Curve[i].TempC < p.Curve[j].TempC
	})
}

func cloneConfig(c Config) Config {
	curveCopy := make([]CurvePoint, len(c.Perf.Curve))
	copy(curveCopy, c.Perf.Curve)
	perfCopy := c.Perf
	perfCopy.Curve = curveCopy
	out := Config{
		ActiveProfileID: c.ActiveProfileID,
		RefreshMode:     c.RefreshMode,
		Perf:            perfCopy,
		Profiles:        make([]Profile, len(c.Profiles)),
	}
	for i, p := range c.Profiles {
		keysCopy := make(map[string]string, len(p.Keys))
		for k, v := range p.Keys {
			keysCopy[k] = v
		}
		p.Keys = keysCopy
		out.Profiles[i] = p
	}
	return out
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func (s *Store) ActiveProfile() Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.cfg.Profiles {
		if p.ID == s.cfg.ActiveProfileID {
			return cloneProfile(p)
		}
	}
	return cloneProfile(s.cfg.Profiles[0])
}

func cloneProfile(p Profile) Profile {
	keysCopy := make(map[string]string, len(p.Keys))
	for k, v := range p.Keys {
		keysCopy[k] = v
	}
	p.Keys = keysCopy
	return p
}

func (s *Store) FindProfile(idOrName string) (Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	target := strings.ToLower(strings.TrimSpace(idOrName))
	for _, p := range s.cfg.Profiles {
		if strings.ToLower(p.ID) == target || strings.ToLower(p.Name) == target {
			return cloneProfile(p), true
		}
	}
	return Profile{}, false
}

func (s *Store) Update(fn func(c *Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)
	if err := fn(&next); err != nil {
		return cloneConfig(s.cfg), err
	}
	normalize(&next)
	s.cfg = next
	if err := s.saveLocked(); err != nil {
		return cloneConfig(s.cfg), err
	}
	return cloneConfig(s.cfg), nil
}

func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
