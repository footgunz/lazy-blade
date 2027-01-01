package hid

import (
	"testing"

	"lazy-blade/internal/keymap"
)

func TestCapturedChecksums(t *testing.T) {
	tests := []struct {
		name    string
		report  [ReportSize]byte
		wantCRC byte
	}{
		{
			name:    "SetBrightness 100% (0xFF)",
			report:  ReportSetBrightness(0x0D, 0xFF),
			wantCRC: 0xF8,
		},
		{
			name:    "SetBrightness 50% (0x80)",
			report:  ReportSetBrightness(0x0E, 0x80),
			wantCRC: 0x87,
		},
		{
			name:    "SetBrightness 0% (0x00)",
			report:  ReportSetBrightness(0x0F, 0x00),
			wantCRC: 0x07,
		},
		{
			name:    "Logo Static Effect",
			report:  ReportSetLogoEffect(0x15, LogoEffectStatic),
			wantCRC: 0x06,
		},
		{
			name:    "Logo Breathing Effect",
			report:  ReportSetLogoEffect(0x1B, LogoEffectBreathing),
			wantCRC: 0x04,
		},
		{
			name:    "Logo State On",
			report:  ReportSetLogoState(0x16, true),
			wantCRC: 0x05,
		},
		{
			name:    "Logo State Off",
			report:  ReportSetLogoState(0x18, false),
			wantCRC: 0x04,
		},
		{
			name:    "Enter Custom Frame Mode",
			report:  ReportSetCustomFrameMode(0x0B),
			wantCRC: 0x0E,
		},
		{
			name:    "Get Device Mode",
			report:  ReportGetDeviceMode(0x0A),
			wantCRC: 0x86,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.report[0] != 0x00 {
				t.Fatalf("report ID = 0x%02X, want 0x00", tc.report[0])
			}
			got := tc.report[1+88]
			if got != tc.wantCRC {
				t.Fatalf("CRC = 0x%02X, want 0x%02X", got, tc.wantCRC)
			}
		})
	}
}

func TestRowFrameMatchesBaselineCapture(t *testing.T) {
	// Baseline Capture 1 Row 0: col 0 black, cols 1..15 = #00000d -> CRC 0xC1
	var cols [keymap.Cols]keymap.RGB
	for c := 1; c < keymap.Cols; c++ {
		cols[c] = keymap.RGB{R: 0, G: 0, B: 0x0D}
	}
	rep := ReportSetRow(0x13, 0, cols)
	if rep[1+88] != 0xC1 {
		t.Fatalf("Row 0 CRC = 0x%02X, want 0xC1", rep[1+88])
	}
}
