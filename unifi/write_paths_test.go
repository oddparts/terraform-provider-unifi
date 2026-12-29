package unifi

import (
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// TestEveryKitSurfaceWritesTheMembersItNames checks each resource's fields
// against the SDK patch they write.
func TestEveryKitSurfaceWritesTheMembersItNames(t *testing.T) {
	seen := []string{
		patchedSurface(t, aclRuleKitSpec()),
		patchedSurface(t, apGroupKitSpec()),
		patchedSurface(t, bgpKitSpec()),
		patchedSurface(t, clientKitSpec()),
		patchedSurface(t, clientQosRateKitSpec()),
		patchedSurface(t, contentFilteringKitSpec()),
		patchedSurface(t, deviceKitSpec()),
		patchedSurface(t, dhcpOptionKitSpec()),
		patchedSurface(t, dnsRecordKitSpec()),
		patchedSurface(t, dpiAppKitSpec()),
		patchedSurface(t, dpiGroupKitSpec()),
		patchedSurface(t, dynamicDNSKitSpec()),
		patchedSurface(t, firewallGroupKitSpec()),
		patchedSurface(t, firewallPolicyKitSpec()),
		patchedSurface(t, firewallPolicyOrderKitSpec()),
		patchedSurface(t, firewallRuleKitSpec()),
		patchedSurface(t, firewallZoneKitSpec()),
		patchedSurface(t, globalConfigNetworkKitSpec()),
		patchedSurface(t, hotspotOpKitSpec()),
		patchedSurface(t, hotspotPackageKitSpec()),
		patchedSurface(t, natKitSpec()),
		patchedSurface(t, networkKitSpec()),
		patchedSurface(t, ospfRouterKitSpec()),
		patchedSurface(t, portForwardKitSpec()),
		patchedSurface(t, portProfileKitSpec()),
		patchedSurface(t, powerSupervisorKitSpec()),
		patchedSurface(t, qosRuleKitSpec()),
		patchedSurface(t, radiusProfileKitSpec()),
		patchedSurface(t, radiusUserKitSpec()),
		patchedSurface(t, scheduleTaskKitSpec()),
		patchedSurface(t, siteKitSpec()),
		patchedSurface(t, siteToSiteVPNKitSpec()),
		patchedSurface(t, staticRouteKitSpec()),
		patchedSurface(t, trafficRouteKitSpec()),
		patchedSurface(t, vpnClientKitSpec()),
		patchedSurface(t, vpnServerKitSpec()),
		patchedSurface(t, wanKitSpec()),
		patchedSurface(t, wanSlaKitSpec()),
		patchedSurface(t, wireguardPeerKitSpec()),
		patchedSurface(t, wlanGroupKitSpec()),
		patchedSurface(t, wlanKitSpec()),
	}
	if served := kitServedSurfaces(t); len(seen) != len(served) {
		t.Errorf("checked %d of %d resources", len(seen), len(served))
	}
}

// patchedSurface checks a surface that writes through an SDK patch, where
// every field names the patch member it sets, and returns its name.
func patchedSurface[M, S any](t *testing.T, spec resourcekit.Spec[M, S]) string {
	t.Helper()
	for _, problem := range spec.PatchProblems() {
		t.Error(problem)
	}
	return spec.TypeName
}
