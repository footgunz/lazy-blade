//go:build windows

package hid

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/footgunz/lazy-blade/internal/keymap"
)

const (
	digcfPresent         = 0x00000002
	digcfDeviceInterface = 0x00000010
	fileShareRead        = 0x00000001
	fileShareWrite       = 0x00000002
	openExisting         = 3
)

var (
	modSetupAPI = syscall.NewLazyDLL("setupapi.dll")
	modHID      = syscall.NewLazyDLL("hid.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procHidDGetHidGuid               = modHID.NewProc("HidD_GetHidGuid")
	procHidDSetFeature               = modHID.NewProc("HidD_SetFeature")
	procHidDGetFeature               = modHID.NewProc("HidD_GetFeature")
	procSetupDiGetClassDevsW         = modSetupAPI.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInterfaces  = modSetupAPI.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceIfaceDetailW = modSetupAPI.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyDeviceInfoList = modSetupAPI.NewProc("SetupDiDestroyDeviceInfoList")
	procCreateFileW                  = modKernel32.NewProc("CreateFileW")
	procCloseHandle                  = modKernel32.NewProc("CloseHandle")
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type spDeviceInterfaceData struct {
	cbSize             uint32
	interfaceClassGuid guid
	flags              uint32
	reserved           uintptr
}

type DeviceStatus struct {
	DevicePath       string `json:"devicePath"`
	DeviceMode       uint8  `json:"deviceMode"`
	Brightness       uint8  `json:"brightness"`
	BrightnessPct    int    `json:"brightnessPct"`
	BrightnessStatus uint8  `json:"brightnessStatus"`
	BacklightAwake   bool   `json:"backlightAwake"`
	LogoOn           bool   `json:"logoOn"`
	LogoEffect       uint8  `json:"logoEffect"`
}

type PerfStatus struct {
	PerfMode  uint8 `json:"perfMode"` // 0=Balanced, 4=Custom
	FanManual bool  `json:"fanManual"`
	FanRPM    int   `json:"fanRpm"`
	MinRPM    int   `json:"minRpm"`
	MaxRPM    int   `json:"maxRpm"`
	CPUBoost  uint8 `json:"cpuBoost"` // 0..3
	GPUBoost  uint8 `json:"gpuBoost"` // 0..2
}

type ApplyResult struct {
	BrightnessStatus uint8
	BacklightAwake   bool
}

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

// FindMI02Path locates the Razer Blade 14 (VID_1532&PID_0270) MI_02 HID path.
func FindMI02Path() (string, error) {
	var hidGUID guid
	procHidDGetHidGuid.Call(uintptr(unsafe.Pointer(&hidGUID)))

	devInfo, _, err := procSetupDiGetClassDevsW.Call(
		uintptr(unsafe.Pointer(&hidGUID)),
		0,
		0,
		uintptr(digcfPresent|digcfDeviceInterface),
	)
	if devInfo == uintptr(syscall.InvalidHandle) {
		return "", fmt.Errorf("SetupDiGetClassDevsW failed: %w", err)
	}
	defer procSetupDiDestroyDeviceInfoList.Call(devInfo)

	for index := uint32(0); ; index++ {
		var ifaceData spDeviceInterfaceData
		ifaceData.cbSize = uint32(unsafe.Sizeof(ifaceData))
		r1, _, _ := procSetupDiEnumDeviceInterfaces.Call(
			devInfo,
			0,
			uintptr(unsafe.Pointer(&hidGUID)),
			uintptr(index),
			uintptr(unsafe.Pointer(&ifaceData)),
		)
		if r1 == 0 {
			break
		}

		var reqSize uint32
		procSetupDiGetDeviceIfaceDetailW.Call(
			devInfo,
			uintptr(unsafe.Pointer(&ifaceData)),
			0,
			0,
			uintptr(unsafe.Pointer(&reqSize)),
			0,
		)
		if reqSize < 6 {
			continue
		}

		buf := make([]byte, reqSize)
		cbSize := uint32(6)
		if unsafe.Sizeof(uintptr(0)) == 8 {
			cbSize = 8
		}
		binary.LittleEndian.PutUint32(buf[0:4], cbSize)

		r1, _, _ = procSetupDiGetDeviceIfaceDetailW.Call(
			devInfo,
			uintptr(unsafe.Pointer(&ifaceData)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(reqSize),
			uintptr(unsafe.Pointer(&reqSize)),
			0,
		)
		if r1 == 0 {
			continue
		}

		path := utf16BytesToString(buf[4:])
		lower := strings.ToLower(path)
		if strings.Contains(lower, "vid_1532") &&
			strings.Contains(lower, "pid_0270") &&
			strings.Contains(lower, "mi_02") {
			return path, nil
		}
	}

	return "", errors.New("razer blade 14 HID interface (VID_1532&PID_0270&MI_02) not found")
}

func utf16BytesToString(b []byte) string {
	n := len(b) / 2
	u16 := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	return syscall.UTF16ToString(u16)
}

func openMI02() (syscall.Handle, string, error) {
	path, err := FindMI02Path()
	if err != nil {
		return syscall.InvalidHandle, "", err
	}
	pathUTF16, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return syscall.InvalidHandle, "", err
	}
	// dwDesiredAccess = 0 works without admin rights or WinUSB on MI_02!
	h, _, callErr := procCreateFileW.Call(
		uintptr(unsafe.Pointer(pathUTF16)),
		0,
		uintptr(fileShareRead|fileShareWrite),
		0,
		uintptr(openExisting),
		0,
		0,
	)
	if syscall.Handle(h) == syscall.InvalidHandle {
		return syscall.InvalidHandle, path, fmt.Errorf("CreateFileW(%s) failed: %w", path, callErr)
	}
	return syscall.Handle(h), path, nil
}

func closeHandle(h syscall.Handle) {
	if h != 0 && h != syscall.InvalidHandle {
		procCloseHandle.Call(uintptr(h))
	}
}

func setFeature(h syscall.Handle, report *[ReportSize]byte) error {
	r1, _, err := procHidDSetFeature.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&report[0])),
		uintptr(ReportSize),
	)
	if r1 == 0 {
		return fmt.Errorf("HidD_SetFeature failed: %w", err)
	}
	return nil
}

func getFeature(h syscall.Handle) ([ReportSize]byte, error) {
	var resp [ReportSize]byte
	resp[0] = 0x00
	r1, _, err := procHidDGetFeature.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&resp[0])),
		uintptr(ReportSize),
	)
	if r1 == 0 {
		return resp, fmt.Errorf("HidD_GetFeature failed: %w", err)
	}
	return resp, nil
}

func sendAndRead(h syscall.Handle, req [ReportSize]byte) ([ReportSize]byte, error) {
	if err := setFeature(h, &req); err != nil {
		return [ReportSize]byte{}, err
	}
	time.Sleep(12 * time.Millisecond)
	return getFeature(h)
}

// QueryStatus reads current device mode, backlight brightness/awake state, and lid logo state.
func (c *Controller) QueryStatus() (DeviceStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, path, err := openMI02()
	if err != nil {
		return DeviceStatus{}, err
	}
	defer closeHandle(h)

	st := DeviceStatus{DevicePath: path}

	if resp, err := sendAndRead(h, ReportGetDeviceMode(c.nextTx())); err == nil {
		st.DeviceMode = resp[1+8]
	}
	if resp, err := sendAndRead(h, ReportGetBrightness(c.nextTx())); err == nil {
		st.BrightnessStatus = resp[1+0]
		st.BacklightAwake = resp[1+0] == StatusSuccess
		st.Brightness = resp[1+10]
		st.BrightnessPct = LevelToPercent(st.Brightness)
	}
	if resp, err := sendAndRead(h, ReportGetLogoState(c.nextTx())); err == nil {
		st.LogoOn = resp[1+10] != 0
	}
	if resp, err := sendAndRead(h, ReportGetLogoEffect(c.nextTx())); err == nil {
		st.LogoEffect = resp[1+10]
	}
	return st, nil
}

// IsBacklightAwake probes whether the hardware backlight controller is awake (status 0x02 vs 0x05).
func (c *Controller) IsBacklightAwake() (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, _, err := openMI02()
	if err != nil {
		return false, err
	}
	defer closeHandle(h)

	resp, err := sendAndRead(h, ReportGetBrightness(c.nextTx()))
	if err != nil {
		return false, err
	}
	return resp[1+0] == StatusSuccess, nil
}

// SetBrightness updates keyboard backlight brightness (0..255).
func (c *Controller) SetBrightness(level uint8) (uint8, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, _, err := openMI02()
	if err != nil {
		return 0, err
	}
	defer closeHandle(h)

	resp, err := sendAndRead(h, ReportSetBrightness(c.nextTx(), level))
	if err != nil {
		return 0, err
	}
	return resp[1+0], nil
}

// SetLogo sets the lid logo on (static) or off.
func (c *Controller) SetLogo(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, _, err := openMI02()
	if err != nil {
		return err
	}
	defer closeHandle(h)

	if _, err := sendAndRead(h, ReportSetLogoEffect(c.nextTx(), LogoEffectStatic)); err != nil {
		return err
	}
	if _, err := sendAndRead(h, ReportSetLogoState(c.nextTx(), on)); err != nil {
		return err
	}
	return nil
}

// Apply writes custom per-key mode, brightness, all 6 matrix rows, and lid logo state.
// Order is hardware-verified: CUSTOM_FRAME mode first, then brightness, then rows, then lid logo.
func (c *Controller) Apply(matrix keymap.Matrix, brightness uint8, logoOn bool) (ApplyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, _, err := openMI02()
	if err != nil {
		return ApplyResult{}, err
	}
	defer closeHandle(h)

	// 1. Activate Custom Frame mode first (required before SetBrightness succeeds)
	if _, err := sendAndRead(h, ReportSetCustomFrameMode(c.nextTx())); err != nil {
		return ApplyResult{}, fmt.Errorf("set custom frame mode: %w", err)
	}

	// 2. Set keyboard brightness
	briResp, err := sendAndRead(h, ReportSetBrightness(c.nextTx(), brightness))
	if err != nil {
		return ApplyResult{}, fmt.Errorf("set brightness: %w", err)
	}
	res := ApplyResult{
		BrightnessStatus: briResp[1+0],
		BacklightAwake:   briResp[1+0] == StatusSuccess,
	}

	// 3. Send 6 matrix rows back-to-back (~2.5ms spacing, matching Synapse)
	for row := uint8(0); row < keymap.Rows; row++ {
		rep := ReportSetRow(c.nextTx(), row, matrix[row])
		if err := setFeature(h, &rep); err != nil {
			return res, fmt.Errorf("set row %d: %w", row, err)
		}
		time.Sleep(3 * time.Millisecond)
	}

	// 4. Set lid logo state (Static On or Off)
	if _, err := sendAndRead(h, ReportSetLogoEffect(c.nextTx(), LogoEffectStatic)); err != nil {
		return res, fmt.Errorf("set logo effect: %w", err)
	}
	if _, err := sendAndRead(h, ReportSetLogoState(c.nextTx(), logoOn)); err != nil {
		return res, fmt.Errorf("set logo state: %w", err)
	}

	return res, nil
}

// QueryPerfStatus reads performance mode, manual fan flag, target RPM, RPM bounds, and CPU/GPU boost.
func (c *Controller) QueryPerfStatus() (PerfStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, _, err := openMI02()
	if err != nil {
		return PerfStatus{}, err
	}
	defer closeHandle(h)

	st := PerfStatus{MinRPM: MinFanRPM, MaxRPM: MaxFanRPM}
	if resp, err := sendAndRead(h, ReportGetPowerMode(c.nextTx(), 0x01)); err == nil && resp[1+0] == StatusSuccess {
		st.PerfMode = resp[1+10]
		st.FanManual = resp[1+11] != 0
	}
	if resp, err := sendAndRead(h, ReportGetFanRPM(c.nextTx(), 0x01)); err == nil && resp[1+0] == StatusSuccess {
		st.FanRPM = int(resp[1+10]) * 100
	}
	if resp, err := sendAndRead(h, ReportGetFanLimits(c.nextTx())); err == nil && resp[1+0] == StatusSuccess {
		if resp[1+14] >= 20 && resp[1+14] <= 60 {
			st.MinRPM = int(resp[1+14]) * 100
		}
		if resp[1+17] >= 30 && resp[1+17] <= 70 {
			st.MaxRPM = int(resp[1+17]) * 100
		}
	}
	if resp, err := sendAndRead(h, ReportGetBoost(c.nextTx(), BoostTargetCPU)); err == nil && resp[1+0] == StatusSuccess {
		st.CPUBoost = resp[1+10]
	}
	if resp, err := sendAndRead(h, ReportGetBoost(c.nextTx(), BoostTargetGPU)); err == nil && resp[1+0] == StatusSuccess {
		st.GPUBoost = resp[1+10]
	}
	return st, nil
}

// SetBalancedAuto puts both fan zones into Balanced mode with hardware Auto fan control.
func (c *Controller) SetBalancedAuto() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	h, _, err := openMI02()
	if err != nil {
		return err
	}
	defer closeHandle(h)

	if _, err := sendAndRead(h, ReportSetPowerMode(c.nextTx(), 0x01, PerfModeBalanced, FanAuto)); err != nil {
		return err
	}
	if _, err := sendAndRead(h, ReportSetPowerMode(c.nextTx(), 0x02, PerfModeBalanced, FanAuto)); err != nil {
		return err
	}
	return nil
}

// SetBalancedManualRPM puts both zones into Balanced + Manual mode and sets target RPM (3300..5400).
func (c *Controller) SetBalancedManualRPM(rpm int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	clamped := ClampRPM(rpm)
	val := byte(clamped / 100)

	h, _, err := openMI02()
	if err != nil {
		return 0, err
	}
	defer closeHandle(h)

	if _, err := sendAndRead(h, ReportSetPowerMode(c.nextTx(), 0x01, PerfModeBalanced, FanManual)); err != nil {
		return 0, err
	}
	if _, err := sendAndRead(h, ReportSetPowerMode(c.nextTx(), 0x02, PerfModeBalanced, FanManual)); err != nil {
		return 0, err
	}
	if _, err := sendAndRead(h, ReportSetFanRPM(c.nextTx(), 0x01, val)); err != nil {
		return 0, err
	}
	if _, err := sendAndRead(h, ReportSetFanRPM(c.nextTx(), 0x02, val)); err != nil {
		return 0, err
	}
	return clamped, nil
}

// SetCustomBoost activates Custom performance mode (Auto fan) and configures CPU (0..3) and GPU (0..2) boost.
func (c *Controller) SetCustomBoost(cpuLevel, gpuLevel uint8) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if cpuLevel > 3 {
		cpuLevel = 3
	}
	if gpuLevel > 2 {
		gpuLevel = 2
	}

	h, _, err := openMI02()
	if err != nil {
		return err
	}
	defer closeHandle(h)

	if _, err := sendAndRead(h, ReportSetPowerMode(c.nextTx(), 0x01, PerfModeCustom, FanAuto)); err != nil {
		return err
	}
	if _, err := sendAndRead(h, ReportSetPowerMode(c.nextTx(), 0x02, PerfModeCustom, FanAuto)); err != nil {
		return err
	}
	if _, err := sendAndRead(h, ReportSetBoost(c.nextTx(), BoostTargetCPU, cpuLevel)); err != nil {
		return err
	}
	if _, err := sendAndRead(h, ReportSetBoost(c.nextTx(), BoostTargetGPU, gpuLevel)); err != nil {
		return err
	}
	return nil
}
