//go:build windows

package sensors

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	modNVML             = syscall.NewLazyDLL("nvml.dll")
	procNvmlInitV2      = modNVML.NewProc("nvmlInit_v2")
	procNvmlShutdown    = modNVML.NewProc("nvmlShutdown")
	procNvmlGetHandle   = modNVML.NewProc("nvmlDeviceGetHandleByIndex_v2")
	procNvmlGetTemp     = modNVML.NewProc("nvmlDeviceGetTemperature")
	procNvmlGetPower    = modNVML.NewProc("nvmlDeviceGetPowerUsage")
	procNvmlGetUtil     = modNVML.NewProc("nvmlDeviceGetUtilizationRates")
	modKernel32         = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemTimes  = modKernel32.NewProc("GetSystemTimes")
)

type nvmlUtilization struct {
	GPU    uint32
	Memory uint32
}

type fileTime struct {
	Low  uint32
	High uint32
}

func (ft fileTime) uint64() uint64 {
	return (uint64(ft.High) << 32) | uint64(ft.Low)
}

type Reading struct {
	GPUAvailable bool    `json:"gpuAvailable"`
	GPUTempC     int     `json:"gpuTempC"`
	GPUPowerW    float64 `json:"gpuPowerW"`
	GPUUtilPct   int     `json:"gpuUtilPct"`
	CPULoadPct   int     `json:"cpuLoadPct"`
}

type Reader struct {
	mu          sync.Mutex
	nvmlReady   bool
	gpuHandle   uintptr
	hasPrevCPU  bool
	prevIdle    uint64
	prevKernel  uint64
	prevUser    uint64
}

func NewReader() *Reader {
	r := &Reader{}
	r.initNVML()
	return r
}

func (r *Reader) initNVML() {
	if err := modNVML.Load(); err != nil {
		return
	}
	rc, _, _ := procNvmlInitV2.Call()
	if rc != 0 {
		return
	}
	var dev uintptr
	rc, _, _ = procNvmlGetHandle.Call(0, uintptr(unsafe.Pointer(&dev)))
	if rc != 0 || dev == 0 {
		procNvmlShutdown.Call()
		return
	}
	r.nvmlReady = true
	r.gpuHandle = dev
}

func (r *Reader) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nvmlReady {
		procNvmlShutdown.Call()
		r.nvmlReady = false
		r.gpuHandle = 0
	}
}

func (r *Reader) Read() Reading {
	r.mu.Lock()
	defer r.mu.Unlock()

	var out Reading

	// Read CPU load % via GetSystemTimes delta
	var idle, kernel, user fileTime
	if r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	); r1 != 0 {
		i64, k64, u64 := idle.uint64(), kernel.uint64(), user.uint64()
		if r.hasPrevCPU {
			dIdle := i64 - r.prevIdle
			dTotal := (k64 - r.prevKernel) + (u64 - r.prevUser)
			if dTotal > 0 && dTotal >= dIdle {
				out.CPULoadPct = int(((dTotal - dIdle) * 100) / dTotal)
			}
		}
		r.prevIdle, r.prevKernel, r.prevUser = i64, k64, u64
		r.hasPrevCPU = true
	}

	if !r.nvmlReady {
		r.initNVML()
	}
	if !r.nvmlReady {
		return out
	}

	var temp uint32
	if rc, _, _ := procNvmlGetTemp.Call(r.gpuHandle, 0, uintptr(unsafe.Pointer(&temp))); rc == 0 {
		out.GPUAvailable = true
		out.GPUTempC = int(temp)
	}
	var powerMw uint32
	if rc, _, _ := procNvmlGetPower.Call(r.gpuHandle, uintptr(unsafe.Pointer(&powerMw))); rc == 0 {
		out.GPUPowerW = float64(powerMw) / 1000.0
	}
	var util nvmlUtilization
	if rc, _, _ := procNvmlGetUtil.Call(r.gpuHandle, uintptr(unsafe.Pointer(&util))); rc == 0 {
		out.GPUUtilPct = int(util.GPU)
	}

	return out
}
