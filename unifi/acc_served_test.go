package unifi

import (
	"os"
	"slices"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/livetest"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/quirks"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// skipUnlessServed skips an acceptance test whose SDK type the running
// controller's release no longer serves. The version is the one the harness
// verified and exported, and the SDK's measurement decides, so the skip
// follows whichever lane is running.
func skipUnlessServed(t *testing.T, sdkType string) {
	t.Helper()
	// A name the SDK does not list would never skip, which reads the same as
	// a served type. Refuse it, including once the SDK serves the type again
	// and the call has become dead weight.
	if _, ok := ui.NotServed[sdkType]; !ok {
		t.Fatalf("skipUnlessServed(%q): ui.NotServed does not list that type", sdkType)
	}
	if os.Getenv("TF_ACC") == "" {
		return // resource.Test skips on its own
	}
	version := os.Getenv(livetest.ControllerVersionEnv)
	if version == "" {
		t.Fatalf("%s is unset: the acceptance harness did not export the controller's version",
			livetest.ControllerVersionEnv)
	}
	if slices.Contains(quirks.For(version).NotServed, sdkType) {
		t.Skipf("UniFi Network %s does not serve %s (%s)", version, sdkType, ui.NotServed[sdkType].Observed)
	}
}

// skipOnNetwork11 skips an acceptance test on a Network 11 or later
// controller, for a refusal the SDK does not record in a form the test could
// work around. reason says what 11 refuses.
func skipOnNetwork11(t *testing.T, reason string) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		return // resource.Test skips on its own
	}
	version := os.Getenv(livetest.ControllerVersionEnv)
	if version == "" {
		t.Fatalf("%s is unset: the acceptance harness did not export the controller's version",
			livetest.ControllerVersionEnv)
	}
	if resourcekit.ControllerMajor(version) >= 11 {
		t.Skipf("UniFi Network %s: %s", version, reason)
	}
}

func TestSkipOnNetwork11FollowsTheExportedRelease(t *testing.T) {
	t.Setenv("TF_ACC", "1")
	for _, testCase := range []struct {
		version  string
		wantSkip bool
	}{
		{ui.FloorVersion, false},
		{ui.UnifiVersion, true},
	} {
		t.Setenv(livetest.ControllerVersionEnv, testCase.version)
		var inner *testing.T
		t.Run(testCase.version, func(t *testing.T) {
			inner = t
			skipOnNetwork11(t, "test reason")
		})
		if inner.Skipped() != testCase.wantSkip {
			t.Errorf("%s: skipped = %v, want %v", testCase.version, inner.Skipped(), testCase.wantSkip)
		}
	}
}

func TestSkipUnlessServedFollowsTheExportedRelease(t *testing.T) {
	t.Setenv("TF_ACC", "1")
	for _, testCase := range []struct {
		version  string
		wantSkip bool
	}{
		{ui.FloorVersion, false},
		{ui.UnifiVersion, true},
	} {
		t.Setenv(livetest.ControllerVersionEnv, testCase.version)
		var inner *testing.T
		t.Run(testCase.version, func(t *testing.T) {
			inner = t
			skipUnlessServed(t, "FirewallRule")
		})
		if inner.Skipped() != testCase.wantSkip {
			t.Errorf("%s: skipped = %v, want %v", testCase.version, inner.Skipped(), testCase.wantSkip)
		}
	}
}
