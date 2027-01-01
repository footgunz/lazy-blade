package fanctrl

import (
	"testing"

	"lazy-blade/internal/config"
	"lazy-blade/internal/hid"
)

func TestEvaluateCurve(t *testing.T) {
	cfg := config.DefaultPerfConfig()
	// Default: AutoBelowTempC=52, points: 55->3300, 65->4000, 75->4800, 82->5400

	// Below idle cutoff when not manual -> Hardware Auto
	if man, rpm, em := EvaluateCurve(45, cfg, false); man || rpm != 0 || em {
		t.Fatalf("45C (auto): got man=%v rpm=%d em=%v, want auto", man, rpm, em)
	}

	// Hysteresis: currently manual at 50C (> 52-3=49C) -> stays manual
	if man, rpm, _ := EvaluateCurve(50, cfg, true); !man || rpm != 3300 {
		t.Fatalf("50C (hysteresis): got man=%v rpm=%d, want manual 3300", man, rpm)
	}

	// Drops below hysteresis (49C <= 52-3) -> returns to Hardware Auto
	if man, _, _ := EvaluateCurve(49, cfg, true); man {
		t.Fatalf("49C (below hysteresis): expected return to auto")
	}

	// Midpoint interpolation: 70C halfway between 65->4000 and 75->4800 = 4400 RPM
	if man, rpm, em := EvaluateCurve(70, cfg, true); !man || rpm != 4400 || em {
		t.Fatalf("70C: got man=%v rpm=%d em=%v, want manual 4400", man, rpm, em)
	}

	// Emergency thermal override at 85C -> max RPM
	if man, rpm, em := EvaluateCurve(85, cfg, false); !man || rpm != hid.MaxFanRPM || !em {
		t.Fatalf("85C emergency: got man=%v rpm=%d em=%v, want emergency %d", man, rpm, em, hid.MaxFanRPM)
	}
}
