//go:build linux

package hid

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/footgunz/lazy-blade/internal/keymap"
)

// Linux hidraw ioctl numbers from <linux/hidraw.h>:
//
//	_IOC(_IOC_WRITE|_IOC_READ, 'H', 0x06, len) -> HIDIOCSFEATURE(len)
//	_IOC(_IOC_WRITE|_IOC_READ, 'H', 0x07, len) -> HIDIOCGFEATURE(len)
const (
	iocWriteRead     = 3
	hidrawType       = 'H'
	hidiocSFeature91 = uintptr((iocWriteRead << 30) | (ReportSize << 16) | (hidrawType << 8) | 0x06)
	hidiocGFeature91 = uintptr((iocWriteRead << 30) | (ReportSize << 16) | (hidrawType << 8) | 0x07)
)

type Controller struct {
	mu   sync.Mutex
	txID byte
}

func NewController() *Controller {
	return &Controller{txID: 0x1F}
}

func (c *Controller) nextTx() byte {
	tx := c.txID & 0x1F
	c.txID = (c.txID + 1) & 0x1F
	return tx
}

// FindMI02Path locates the /dev/hidrawN node for Razer Blade 14 (1532:0270) interface 02.
func FindMI02Path() (string, error) {
	entries, err := filepath.Glob("/sys/class/hidraw/hidraw*")
	if err != nil {
		return "", fmt.Errorf("scan /sys/class/hidraw: %w", err)
	}

	var fallback string
	for _, sysDir := range entries {
		ueventBytes, err := os.ReadFile(filepath.Join(sysDir, "device", "uevent"))
		if err != nil {
			continue
		}
		uevent := strings.ToLower(string(ueventBytes))
		if !strings.Contains(uevent, "00001532:00000270") {
			continue
		}

		devNode := filepath.Join("/dev", filepath.Base(sysDir))
		if isInterface02(sysDir, uevent) {
			return devNode, nil
		}
		if fallback == "" {
			fallback = devNode
		}
	}

	if fallback != "" {
		return "", fmt.Errorf("razer blade 14 (1532:0270) hidraw found at %s, but interface 02 (MI_02) not matched", fallback)
	}
	return "", errors.New("razer blade 14 hidraw device (1532:0270 interface 02) not found")
}

func isInterface02(hidrawSysDir, ueventLower string) bool {
	if realDev, err := filepath.EvalSymlinks(filepath.Join(hidrawSysDir, "device")); err == nil {
		cur := realDev
		for i := 0; i < 4; i++ {
			b, err := os.ReadFile(filepath.Join(cur, "bInterfaceNumber"))
			if err == nil {
				return strings.TrimSpace(string(b)) == "02"
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	return strings.Contains(ueventLower, "/input2")
}

func openMI02() (*os.File, string, error) {
	path, err := FindMI02Path()
	if err != nil {
		return nil, "", err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		if os.IsPermission(err) {
			return nil, path, fmt.Errorf("permission denied opening %s (install packaging/linux/99-lazy-blade.rules and reload udev): %w", path, err)
		}
		return nil, path, fmt.Errorf("open %s: %w", path, err)
	}
	return f, path, nil
}

func setFeature(f *os.File, report *[ReportSize]byte) error {
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		hidiocSFeature91,
		uintptr(unsafe.Pointer(&report[0])),
	)
	if errno != 0 {
		return fmt.Errorf("HIDIOCSFEATURE failed: %w", errno)
	}
	return nil
}

func getFeature(f *os.File) ([ReportSize]byte, error) {
	var resp [ReportSize]byte
	resp[0] = 0x00
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		hidiocGFeature91,
		uintptr(unsafe.Pointer(&resp[0])),
	)
	if errno != 0 {
		return resp, fmt.Errorf("HIDIOCGFEATURE failed: %w", errno)
	}
	return resp, nil
}

func sendAndRead(f *os.File, req [ReportSize]byte) ([ReportSize]byte, error) {
	if err := setFeature(f, &req); err != nil {
		return [ReportSize]byte{}, err
	}
	time.Sleep(12 * time.Millisecond)
	return getFeature(f)
}

func (c *Controller) QueryStatus() (DeviceStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, path, err := openMI02()
	if err != nil {
		return DeviceStatus{}, err
	}
	defer func() { _ = f.Close() }()

	st := DeviceStatus{DevicePath: path}

	if resp, err := sendAndRead(f, ReportGetDeviceMode(c.nextTx())); err == nil {
		st.DeviceMode = resp[1+8]
	}
	if resp, err := sendAndRead(f, ReportGetBrightness(c.nextTx())); err == nil {
		st.BrightnessStatus = resp[1+0]
		st.BacklightAwake = resp[1+0] == StatusSuccess
		st.Brightness = resp[1+10]
		st.BrightnessPct = LevelToPercent(st.Brightness)
	}
	if resp, err := sendAndRead(f, ReportGetLogoState(c.nextTx())); err == nil {
		st.LogoOn = resp[1+10] != 0
	}
	if resp, err := sendAndRead(f, ReportGetLogoEffect(c.nextTx())); err == nil {
		st.LogoEffect = resp[1+10]
	}
	return st, nil
}

func (c *Controller) IsBacklightAwake() (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, _, err := openMI02()
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	resp, err := sendAndRead(f, ReportGetBrightness(c.nextTx()))
	if err != nil {
		return false, err
	}
	return resp[1+0] == StatusSuccess, nil
}

func (c *Controller) SetBrightness(level uint8) (uint8, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, _, err := openMI02()
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	resp, err := sendAndRead(f, ReportSetBrightness(c.nextTx(), level))
	if err != nil {
		return 0, err
	}
	return resp[1+0], nil
}

func (c *Controller) SetLogo(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, _, err := openMI02()
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if _, err := sendAndRead(f, ReportSetLogoEffect(c.nextTx(), LogoEffectStatic)); err != nil {
		return err
	}
	if _, err := sendAndRead(f, ReportSetLogoState(c.nextTx(), on)); err != nil {
		return err
	}
	return nil
}

func (c *Controller) Apply(matrix keymap.Matrix, brightness uint8, logoOn bool) (ApplyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, _, err := openMI02()
	if err != nil {
		return ApplyResult{}, err
	}
	defer func() { _ = f.Close() }()

	if _, err := sendAndRead(f, ReportSetCustomFrameMode(c.nextTx())); err != nil {
		return ApplyResult{}, fmt.Errorf("set custom frame mode: %w", err)
	}

	briResp, err := sendAndRead(f, ReportSetBrightness(c.nextTx(), brightness))
	if err != nil {
		return ApplyResult{}, fmt.Errorf("set brightness: %w", err)
	}
	res := ApplyResult{
		BrightnessStatus: briResp[1+0],
		BacklightAwake:   briResp[1+0] == StatusSuccess,
	}

	for row := uint8(0); row < keymap.Rows; row++ {
		rep := ReportSetRow(c.nextTx(), row, matrix[row])
		if err := setFeature(f, &rep); err != nil {
			return res, fmt.Errorf("set row %d: %w", row, err)
		}
		time.Sleep(3 * time.Millisecond)
	}

	if _, err := sendAndRead(f, ReportSetLogoEffect(c.nextTx(), LogoEffectStatic)); err != nil {
		return res, fmt.Errorf("set logo effect: %w", err)
	}
	if _, err := sendAndRead(f, ReportSetLogoState(c.nextTx(), logoOn)); err != nil {
		return res, fmt.Errorf("set logo state: %w", err)
	}

	return res, nil
}

func (c *Controller) QueryPerfStatus() (PerfStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, _, err := openMI02()
	if err != nil {
		return PerfStatus{}, err
	}
	defer func() { _ = f.Close() }()

	st := PerfStatus{MinRPM: MinFanRPM, MaxRPM: MaxFanRPM}
	if resp, err := sendAndRead(f, ReportGetPowerMode(c.nextTx(), 0x01)); err == nil && resp[1+0] == StatusSuccess {
		st.PerfMode = resp[1+10]
		st.FanManual = resp[1+11] != 0
	}
	if resp, err := sendAndRead(f, ReportGetFanRPM(c.nextTx(), 0x01)); err == nil && resp[1+0] == StatusSuccess {
		st.FanRPM = int(resp[1+10]) * 100
	}
	if resp, err := sendAndRead(f, ReportGetFanLimits(c.nextTx())); err == nil && resp[1+0] == StatusSuccess {
		if resp[1+14] >= 20 && resp[1+14] <= 60 {
			st.MinRPM = int(resp[1+14]) * 100
		}
		if resp[1+17] >= 30 && resp[1+17] <= 70 {
			st.MaxRPM = int(resp[1+17]) * 100
		}
	}
	if resp, err := sendAndRead(f, ReportGetBoost(c.nextTx(), BoostTargetCPU)); err == nil && resp[1+0] == StatusSuccess {
		st.CPUBoost = resp[1+10]
	}
	if resp, err := sendAndRead(f, ReportGetBoost(c.nextTx(), BoostTargetGPU)); err == nil && resp[1+0] == StatusSuccess {
		st.GPUBoost = resp[1+10]
	}
	return st, nil
}

func (c *Controller) SetBalancedAuto() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	f, _, err := openMI02()
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if _, err := sendAndRead(f, ReportSetPowerMode(c.nextTx(), 0x01, PerfModeBalanced, FanAuto)); err != nil {
		return err
	}
	if _, err := sendAndRead(f, ReportSetPowerMode(c.nextTx(), 0x02, PerfModeBalanced, FanAuto)); err != nil {
		return err
	}
	return nil
}

func (c *Controller) SetBalancedManualRPM(rpm int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	clamped := ClampRPM(rpm)
	val := byte(clamped / 100)

	f, _, err := openMI02()
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	if _, err := sendAndRead(f, ReportSetPowerMode(c.nextTx(), 0x01, PerfModeBalanced, FanManual)); err != nil {
		return 0, err
	}
	if _, err := sendAndRead(f, ReportSetPowerMode(c.nextTx(), 0x02, PerfModeBalanced, FanManual)); err != nil {
		return 0, err
	}
	if _, err := sendAndRead(f, ReportSetFanRPM(c.nextTx(), 0x01, val)); err != nil {
		return 0, err
	}
	if _, err := sendAndRead(f, ReportSetFanRPM(c.nextTx(), 0x02, val)); err != nil {
		return 0, err
	}
	return clamped, nil
}

func (c *Controller) SetCustomBoost(cpuLevel, gpuLevel uint8) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if cpuLevel > 3 {
		cpuLevel = 3
	}
	if gpuLevel > 2 {
		gpuLevel = 2
	}

	f, _, err := openMI02()
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if _, err := sendAndRead(f, ReportSetPowerMode(c.nextTx(), 0x01, PerfModeCustom, FanAuto)); err != nil {
		return err
	}
	if _, err := sendAndRead(f, ReportSetPowerMode(c.nextTx(), 0x02, PerfModeCustom, FanAuto)); err != nil {
		return err
	}
	if _, err := sendAndRead(f, ReportSetBoost(c.nextTx(), BoostTargetCPU, cpuLevel)); err != nil {
		return err
	}
	if _, err := sendAndRead(f, ReportSetBoost(c.nextTx(), BoostTargetGPU, gpuLevel)); err != nil {
		return err
	}
	return nil
}
