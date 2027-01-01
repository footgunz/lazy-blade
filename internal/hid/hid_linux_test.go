//go:build linux

package hid

import "testing"

func TestHidrawIoctlConstants(t *testing.T) {
	if hidiocSFeature91 != 0xC05B4806 {
		t.Fatalf("HIDIOCSFEATURE(91) = 0x%X, want 0xC05B4806", hidiocSFeature91)
	}
	if hidiocGFeature91 != 0xC05B4807 {
		t.Fatalf("HIDIOCGFEATURE(91) = 0x%X, want 0xC05B4807", hidiocGFeature91)
	}
}
