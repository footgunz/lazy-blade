package fanctrl

import (
	"log"
	"math"
	"sync"
	"time"

	"github.com/footgunz/lazy-blade/internal/config"
	"github.com/footgunz/lazy-blade/internal/hid"
	"github.com/footgunz/lazy-blade/internal/sensors"
)

const (
	DefaultFailSafeTempC = 78
	MaxFailSafeTempC     = 82
	FailSafeHysteresisC  = 4
	IdleHysteresisC      = 3
	StepHysteresisC      = 2
)

type Status struct {
	Reading           sensors.Reading `json:"reading"`
	EffectivePerfMode string          `json:"effectivePerfMode"`
	EffectiveFanMode  string          `json:"effectiveFanMode"` // "auto" | "manual"
	TargetRPM         int             `json:"targetRpm"`
	EmergencyActive   bool            `json:"emergencyActive"`
	LastError         string          `json:"lastError,omitempty"`
}

func effectiveFailSafe(cfg config.PerfConfig) int {
	t := cfg.FailSafeTempC
	if t <= 0 {
		t = DefaultFailSafeTempC
	}
	if t > MaxFailSafeTempC {
		t = MaxFailSafeTempC
	}
	if t < 65 {
		t = 65
	}
	return t
}

// EvaluateCurve computes whether manual fan mode should be active and the target RPM
// for a given GPU temperature, applying idle hysteresis and a conservative max-fan fail-safe.
func EvaluateCurve(tempC int, cfg config.PerfConfig, currentlyManual bool, currentlyEmergency bool) (useManual bool, targetRPM int, emergency bool) {
	failSafe := effectiveFailSafe(cfg)
	if tempC >= failSafe || (currentlyEmergency && tempC > failSafe-FailSafeHysteresisC) {
		return true, hid.MaxFanRPM, true
	}

	if cfg.AutoBelowTempC > 0 {
		if !currentlyManual && tempC < cfg.AutoBelowTempC {
			return false, 0, false
		}
		if currentlyManual && tempC <= cfg.AutoBelowTempC-IdleHysteresisC {
			return false, 0, false
		}
	}

	pts := cfg.Curve
	if len(pts) == 0 {
		return false, 0, false
	}
	if tempC <= pts[0].TempC {
		return true, hid.ClampRPM(pts[0].RPM), false
	}
	last := pts[len(pts)-1]
	if tempC >= last.TempC {
		return true, hid.ClampRPM(last.RPM), false
	}

	for i := 0; i < len(pts)-1; i++ {
		a, b := pts[i], pts[i+1]
		if tempC >= a.TempC && tempC <= b.TempC {
			if b.TempC == a.TempC {
				return true, hid.ClampRPM(b.RPM), false
			}
			frac := float64(tempC-a.TempC) / float64(b.TempC-a.TempC)
			interp := float64(a.RPM) + frac*float64(b.RPM-a.RPM)
			return true, hid.ClampRPM(int(math.Round(interp))), false
		}
	}
	return true, hid.ClampRPM(last.RPM), false
}

type Manager struct {
	ctrl   *hid.Controller
	store  *config.Store
	reader *sensors.Reader

	mu       sync.RWMutex
	status   Status
	stopCh   chan struct{}
	applyCh  chan struct{}
	stopOnce sync.Once

	lastManual    bool
	lastEmergency bool
	lastRPM       int
	lastTempC     int
	lastPerfMode  string
	lastCPUBoost  int
	lastGPUBoost  int
	hasApplied    bool
	sensorMisses  int
}

func New(ctrl *hid.Controller, store *config.Store) *Manager {
	return &Manager{
		ctrl:    ctrl,
		store:   store,
		reader:  sensors.NewReader(),
		stopCh:  make(chan struct{}),
		applyCh: make(chan struct{}, 1),
	}
}

func (m *Manager) Start() {
	go m.loop()
}

// Stop halts the fan curve loop and ALWAYS reverts the EC to safe Hardware Auto fan mode.
func (m *Manager) Stop() {
	m.stopOnce.Do(func() {
		close(m.stopCh)
		if m.lastManual {
			_ = m.ctrl.SetBalancedAuto()
		}
		m.reader.Close()
	})
}

func (m *Manager) TriggerApply() {
	select {
	case m.applyCh <- struct{}{}:
	default:
	}
}

func (m *Manager) TriggerWake() {
	m.mu.Lock()
	m.hasApplied = false
	m.mu.Unlock()
	m.TriggerApply()
}

func (m *Manager) Snapshot() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

func (m *Manager) loop() {
	// Initial evaluation + apply
	m.tick(true)

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-m.applyCh:
			m.tick(true)
		case <-ticker.C:
			m.tick(false)
		}
	}
}

func (m *Manager) tick(force bool) {
	cfg := m.store.Get().Perf
	reading := m.reader.Read()

	var (
		wantPerf   = cfg.PerfMode
		wantManual bool
		wantRPM    int
		emergency  bool
		errStr     string
	)

	// Determine peak available temperature (GPU on Windows; max(GPU, CPU) on Linux).
	tempOK := false
	controlTempC := 0
	if reading.GPUAvailable {
		tempOK = true
		controlTempC = reading.GPUTempC
	}
	if reading.CPUAvailable {
		if !tempOK || reading.CPUTempC > controlTempC {
			controlTempC = reading.CPUTempC
		}
		tempOK = true
	}

	// On Blade 14 (RZ09-0370), manual fan control runs in Balanced mode (0x00).
	failSafe := effectiveFailSafe(cfg)
	switch cfg.FanMode {
	case config.FanManual:
		wantPerf = config.PerfBalanced
		wantManual = true
		wantRPM = hid.ClampRPM(cfg.ManualRPM)
		if tempOK && (controlTempC >= failSafe || (m.lastEmergency && controlTempC > failSafe-FailSafeHysteresisC)) {
			wantRPM = hid.MaxFanRPM
			emergency = true
		}

	case config.FanCurve:
		wantPerf = config.PerfBalanced
		if !tempOK {
			m.sensorMisses++
			if m.sensorMisses >= 3 || !m.hasApplied {
				// Fail-safe: revert to hardware Auto if temp sensors are unavailable
				wantManual = false
				wantRPM = 0
			} else {
				wantManual = m.lastManual
				wantRPM = m.lastRPM
			}
		} else {
			m.sensorMisses = 0
			useMan, rpm, emerg := EvaluateCurve(controlTempC, cfg, m.lastManual, m.lastEmergency)
			// Apply small deadband when stepping RPM down to avoid fan hunting
			if !force && useMan && m.lastManual && !emerg && rpm < m.lastRPM {
				if m.lastTempC-controlTempC < StepHysteresisC {
					rpm = m.lastRPM
				}
			}
			wantManual = useMan
			wantRPM = rpm
			emergency = emerg
		}

	default: // FanAuto
		wantManual = false
		wantRPM = 0
	}

	changed := force || !m.hasApplied ||
		wantPerf != m.lastPerfMode ||
		wantManual != m.lastManual ||
		(wantManual && wantRPM != m.lastRPM) ||
		(wantPerf == config.PerfCustom && (cfg.CPUBoost != m.lastCPUBoost || cfg.GPUBoost != m.lastGPUBoost))

	if changed {
		var applyErr error
		if wantManual {
			_, applyErr = m.ctrl.SetBalancedManualRPM(wantRPM)
		} else if wantPerf == config.PerfCustom {
			applyErr = m.ctrl.SetCustomBoost(uint8(cfg.CPUBoost), uint8(cfg.GPUBoost))
		} else {
			applyErr = m.ctrl.SetBalancedAuto()
		}

		if applyErr != nil {
			errStr = applyErr.Error()
			log.Printf("fanctrl apply error: %v", applyErr)
		} else {
			m.hasApplied = true
			m.lastPerfMode = wantPerf
			m.lastManual = wantManual
			m.lastEmergency = emergency
			m.lastRPM = wantRPM
			m.lastCPUBoost = cfg.CPUBoost
			m.lastGPUBoost = cfg.GPUBoost
			if tempOK {
				m.lastTempC = controlTempC
			}
		}
	}

	effFan := config.FanAuto
	if wantManual {
		effFan = config.FanManual
	}

	m.mu.Lock()
	m.status = Status{
		Reading:           reading,
		EffectivePerfMode: wantPerf,
		EffectiveFanMode:  effFan,
		TargetRPM:         wantRPM,
		EmergencyActive:   emergency,
		LastError:         errStr,
	}
	m.mu.Unlock()
}
