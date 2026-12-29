package unifi

import (
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
)

func TestGuestZoneDecision(t *testing.T) {
	const hotspot, internal = "u-hotspot", "u-internal"
	for name, testCase := range map[string]struct {
		plannedPurpose, priorPurpose, plannedZone, priorZone, hotspot string
		wantZone                                                      string
		wantProblem                                                   bool
	}{
		// Create: the zone is unknown in the plan, so it reads as "".
		"create guest":            {ui.PurposeGuest, "", "", "", hotspot, hotspot, false},
		"create corporate":        {ui.PurposeCorporate, "", "", "", hotspot, "", false},
		"guest already in zone":   {ui.PurposeGuest, ui.PurposeGuest, hotspot, hotspot, hotspot, "", false},
		"corporate to guest":      {ui.PurposeGuest, ui.PurposeCorporate, internal, internal, hotspot, hotspot, false},
		"guest to corporate":      {ui.PurposeCorporate, ui.PurposeGuest, hotspot, hotspot, hotspot, "", true},
		"guest, site has no zone": {ui.PurposeGuest, "", "", "", "", "", true},
		"corporate unchanged":     {ui.PurposeCorporate, ui.PurposeCorporate, internal, internal, hotspot, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			zone, problem := guestZoneDecision(testCase.plannedPurpose, testCase.priorPurpose,
				testCase.plannedZone, testCase.priorZone, testCase.hotspot)
			if zone != testCase.wantZone {
				t.Errorf("zone = %q, want %q", zone, testCase.wantZone)
			}
			if (problem != "") != testCase.wantProblem {
				t.Errorf("problem = %q, want problem=%v", problem, testCase.wantProblem)
			}
		})
	}
}
