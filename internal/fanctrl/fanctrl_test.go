package fanctrl

import (
	"testing"

	"github.com/footgunz/lazy-blade/internal/config"
	"github.com/footgunz/lazy-blade/internal/hid"
)

func TestEvaluateCurve(t *testing.T) {
	cfg := config.DefaultPerfConfig()
	// Default: AutoBelowTempC=50, FailSafeTempC=78, points: 50->3400, 60->4200, 70->4900, 76->5400

	// Below idle cutoff when not manual -> Hardware Auto
	if man, rpm, em := EvaluateCurve(45, cfg, false, false); man || rpm != 0 || em {
		t.Fatalf("45C (auto): got man=%v rpm=%d em=%v, want auto", man, rpm, em)
	}

	// Hysteresis: currently manual at 48C (> 50-3=47C) -> stays manual
	if man, rpm, _ := EvaluateCurve(48, cfg, true, false); !man || rpm != 3400 {
		t.Fatalf("48C (hysteresis): got man=%v rpm=%d, want manual 3400", man, rpm)
	}

	// Drops below hysteresis (47C <= 50-3) -> returns to Hardware Auto
	if man, _, _ := EvaluateCurve(47, cfg, true, false); man {
		t.Fatalf("47C (below hysteresis): expected return to auto")
	}

	// Midpoint interpolation: 55C halfway between 50->3400 and 60->4200 = 3800 RPM
	if man, rpm, em := EvaluateCurve(55, cfg, true, false); !man || rpm != 3800 || em {
		t.Fatalf("55C: got man=%v rpm=%d em=%v, want manual 3800", man, rpm, em)
	}

	// Conservative fail-safe triggers at 78C -> max 5400 RPM
	if man, rpm, em := EvaluateCurve(78, cfg, false, false); !man || rpm != hid.MaxFanRPM || !em {
		t.Fatalf("78C fail-safe: got man=%v rpm=%d em=%v, want emergency %d", man, rpm, em, hid.MaxFanRPM)
	}

	// Fail-safe hysteresis holds 5400 RPM at 75C (> 78-4=74C)
	if man, rpm, em := EvaluateCurve(75, cfg, true, true); !man || rpm != hid.MaxFanRPM || !em {
		t.Fatalf("75C fail-safe hold: got man=%v rpm=%d em=%v, want emergency hold", man, rpm, em)
	}

	// Releases fail-safe once cooled to 74C (<= 78-4)
	if _, _, em := EvaluateCurve(74, cfg, true, true); em {
		t.Fatalf("74C fail-safe release: expected emergency=false")
	}
}
