package acctestenv_test

import (
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/acctestenv"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/livetest"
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
}
