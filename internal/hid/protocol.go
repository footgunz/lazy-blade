package hid

import (
	"github.com/footgunz/lazy-blade/internal/keymap"
)

const (
	ReportSize = 91 // 1-byte HID Report ID (0x00) + 90-byte Razer command frame
	FrameSize  = 90

	StatusNew         = 0x00
	StatusBusy        = 0x01
	StatusSuccess     = 0x02
	StatusFail        = 0x03
	StatusTimeout     = 0x04
	StatusUnsupported = 0x05

	StorageNoStore = 0x00
	StorageVar     = 0x01

	LEDLogo      = 0x04
	LEDBacklight = 0x05

	LogoEffectStatic    = 0x00
	LogoEffectBreathing = 0x02

	MatrixEffectCustomFrame = 0x05

	// Cooling & Performance (command class 0x0D)
	PerfModeBalanced = 0x00
	PerfModeCustom   = 0x04

	FanAuto   = 0x00
	FanManual = 0x01

	BoostTargetCPU = 0x01
	BoostTargetGPU = 0x02

	MinFanRPM = 3300
	MaxFanRPM = 5400
)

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

// CalcCRC computes the Razer 90-byte XOR checksum over bytes 2..87 inclusive.
func CalcCRC(frame *[FrameSize]byte) byte {
	var crc byte
	for i := 2; i <= 87; i++ {
		crc ^= frame[i]
	}
	return crc
}

// BuildReport constructs a 91-byte Windows HID feature report (Report ID 0x00 + 90-byte frame).
func BuildReport(txID, dataSize, cmdClass, cmdID byte, args []byte) [ReportSize]byte {
	var report [ReportSize]byte
	report[0] = 0x00 // HID Report ID

	var frame [FrameSize]byte
	frame[0] = StatusNew
	frame[1] = txID & 0x1F
	frame[2] = 0x00
	frame[3] = 0x00
	frame[4] = 0x00
	frame[5] = dataSize
	frame[6] = cmdClass
	frame[7] = cmdID
	for i := 0; i < len(args) && i < 80; i++ {
		frame[8+i] = args[i]
	}
	frame[88] = CalcCRC(&frame)
	frame[89] = 0x00

	copy(report[1:], frame[:])
	return report
}

func ReportSetCustomFrameMode(txID byte) [ReportSize]byte {
	return BuildReport(txID, 0x02, 0x03, 0x0A, []byte{MatrixEffectCustomFrame, 0x00})
}

func ReportSetRow(txID byte, row uint8, colors [keymap.Cols]keymap.RGB) [ReportSize]byte {
	var args [52]byte
	args[0] = 0xFF
	args[1] = row
	args[2] = 0x00
	args[3] = keymap.Cols - 1
	for col := 0; col < keymap.Cols; col++ {
		args[4+col*3+0] = colors[col].R
		args[4+col*3+1] = colors[col].G
		args[4+col*3+2] = colors[col].B
	}
	return BuildReport(txID, 0x34, 0x03, 0x0B, args[:])
}

func ReportSetBrightness(txID, level byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x03, 0x03, []byte{StorageVar, LEDBacklight, level})
}

func ReportGetBrightness(txID byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x03, 0x83, []byte{StorageVar, LEDBacklight, 0x00})
}

func ReportSetLogoEffect(txID, effect byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x03, 0x02, []byte{StorageNoStore, LEDLogo, effect})
}

func ReportSetLogoState(txID byte, on bool) [ReportSize]byte {
	state := byte(0x00)
	if on {
		state = 0x01
	}
	return BuildReport(txID, 0x03, 0x03, 0x00, []byte{StorageNoStore, LEDLogo, state})
}

func ReportGetLogoState(txID byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x03, 0x80, []byte{StorageNoStore, LEDLogo, 0x00})
}

func ReportGetLogoEffect(txID byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x03, 0x82, []byte{StorageNoStore, LEDLogo, 0x00})
}

func ReportGetDeviceMode(txID byte) [ReportSize]byte {
	return BuildReport(txID, 0x02, 0x00, 0x84, []byte{0x00, 0x00})
}

func ReportSetPowerMode(txID, zone, perfMode, fanManual byte) [ReportSize]byte {
	return BuildReport(txID, 0x04, 0x0D, 0x02, []byte{0x01, zone, perfMode, fanManual})
}

func ReportGetPowerMode(txID, zone byte) [ReportSize]byte {
	return BuildReport(txID, 0x04, 0x0D, 0x82, []byte{0x01, zone, 0x00, 0x00})
}

func ReportSetFanRPM(txID, zone, rpmDiv100 byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x0D, 0x01, []byte{0x01, zone, rpmDiv100})
}

func ReportGetFanRPM(txID, zone byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x0D, 0x81, []byte{0x01, zone, 0x00})
}

func ReportGetFanLimits(txID byte) [ReportSize]byte {
	return BuildReport(txID, 0x0C, 0x0D, 0x83, make([]byte, 12))
}

func ReportSetBoost(txID, target, level byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x0D, 0x07, []byte{0x01, target, level})
}

func ReportGetBoost(txID, target byte) [ReportSize]byte {
	return BuildReport(txID, 0x03, 0x0D, 0x87, []byte{0x01, target, 0x00})
}

func ClampRPM(rpm int) int {
	if rpm < MinFanRPM {
		return MinFanRPM
	}
	if rpm > MaxFanRPM {
		return MaxFanRPM
	}
	// Round to nearest 100 RPM
	return ((rpm + 50) / 100) * 100
}

func PercentToLevel(pct int) uint8 {
	if pct <= 0 {
		return 0
	}
	if pct >= 100 {
		return 255
	}
	return uint8((pct*255 + 50) / 100)
}

func LevelToPercent(level uint8) int {
	return (int(level)*100 + 127) / 255
}
