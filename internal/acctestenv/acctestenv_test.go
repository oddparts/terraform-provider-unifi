package acctestenv_test

import (
	"testing"

	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
	"oddparts.dev/terraform-provider-unifi/internal/livetest"
)

// TestTheseNamesMatchTheHarness is the only check that acctestenv's
// duplicated declarations still agree with livetest's.
func TestTheseNamesMatchTheHarness(t *testing.T) {
	if acctestenv.EnvAccDeviceMAC != livetest.EnvAccDeviceMAC {
		t.Errorf("device MAC variable: acctestenv says %q, the harness sets %q",
			acctestenv.EnvAccDeviceMAC, livetest.EnvAccDeviceMAC)
	}
	if acctestenv.EnvAccAPMAC != livetest.EnvAccAPMAC {
		t.Errorf("AP MAC variable: acctestenv says %q, the harness sets %q",
			acctestenv.EnvAccAPMAC, livetest.EnvAccAPMAC)
	}
	if acctestenv.EnvAccPDUMAC != livetest.EnvAccPDUMAC {
		t.Errorf("EnvAccPDUMAC = %q, want internal/livetest's %q",
			acctestenv.EnvAccPDUMAC, livetest.EnvAccPDUMAC)
	}
}
