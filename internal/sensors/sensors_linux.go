//go:build linux

package sensors

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Reader struct {
	mu           sync.Mutex
	cpuTempPath  string
	nvidiaPciDir string
	hasNvidiaSMI bool
	hasPrevCPU   bool
	prevIdle     uint64
	prevTotal    uint64
}

func NewReader() *Reader {
	r := &Reader{
		cpuTempPath:  findCPUTempPath(),
		nvidiaPciDir: findNvidiaPCIDir(),
	}
	if _, err := exec.LookPath("nvidia-smi"); err == nil {
		r.hasNvidiaSMI = true
	}
	return r
}

func (r *Reader) Close() {}

// findCPUTempPath locates AMD k10temp / zenpower hwmon temp1_input (falls back to acpitz).
func findCPUTempPath() string {
	hwmons, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	var fallback string
	for _, dir := range hwmons {
		nameBytes, err := os.ReadFile(filepath.Join(dir, "name"))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(strings.ToLower(string(nameBytes)))
		tempFile := filepath.Join(dir, "temp1_input")
		if _, err := os.Stat(tempFile); err != nil {
			continue
		}
		if name == "k10temp" || name == "zenpower" || name == "coretemp" {
			return tempFile
		}
		if name == "acpitz" && fallback == "" {
			fallback = tempFile
		}
	}
	return fallback
}

// findNvidiaPCIDir finds the NVIDIA dGPU sysfs PCI directory (vendor 0x10de, VGA/3D class)
// so we can check runtime_status and avoid waking a suspended Optimus dGPU.
func findNvidiaPCIDir() string {
	devs, _ := filepath.Glob("/sys/bus/pci/devices/*")
	for _, dir := range devs {
		vendor, err := os.ReadFile(filepath.Join(dir, "vendor"))
		if err != nil || strings.TrimSpace(strings.ToLower(string(vendor))) != "0x10de" {
			continue
		}
		cls, err := os.ReadFile(filepath.Join(dir, "class"))
		if err != nil {
			continue
		}
		c := strings.TrimSpace(strings.ToLower(string(cls)))
		if strings.HasPrefix(c, "0x0300") || strings.HasPrefix(c, "0x0302") {
			return dir
		}
	}
	return ""
}

func (r *Reader) isNvidiaSuspended() bool {
	if r.nvidiaPciDir == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(r.nvidiaPciDir, "power", "runtime_status"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(strings.ToLower(string(b))) == "suspended"
}

func (r *Reader) Read() Reading {
	r.mu.Lock()
	defer r.mu.Unlock()

	var out Reading

	// 1. CPU load % from /proc/stat
	if idle, total, ok := readProcStat(); ok {
		if r.hasPrevCPU && total > r.prevTotal {
			dTotal := total - r.prevTotal
			dIdle := idle - r.prevIdle
			if dTotal >= dIdle {
				out.CPULoadPct = int(((dTotal - dIdle) * 100) / dTotal)
			}
		}
		r.prevIdle, r.prevTotal = idle, total
		r.hasPrevCPU = true
	}

	// 2. AMD Ryzen CPU temp from hwmon (k10temp / zenpower / acpitz)
	if r.cpuTempPath != "" {
		if b, err := os.ReadFile(r.cpuTempPath); err == nil {
			if milli, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && milli > 0 {
				out.CPUAvailable = true
				out.CPUTempC = milli / 1000
			}
		}
	}

	// 3. NVIDIA GPU telemetry (skip if Optimus dGPU is runtime-suspended to save battery)
	if r.hasNvidiaSMI && !r.isNvidiaSuspended() {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, "nvidia-smi",
			"--query-gpu=temperature.gpu,power.draw,utilization.gpu",
			"--format=csv,noheader,nounits")
		if raw, err := cmd.Output(); err == nil {
			line := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
			parts := strings.Split(line, ",")
			if len(parts) >= 3 {
				if t, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil {
					out.GPUAvailable = true
					out.GPUTempC = t
				}
				if w, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil {
					out.GPUPowerW = w
				}
				if u, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil {
					out.GPUUtilPct = u
				}
			}
		}
	}

	return out
}

func readProcStat() (idle, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line := strings.SplitN(string(b), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	var vals []uint64
	for _, f := range fields[1:] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		vals = append(vals, v)
		total += v
	}
	idle = vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}
	return idle, total, true
}
