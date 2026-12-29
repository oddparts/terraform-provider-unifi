package unifi

import (
	"context"
	"slices"
	"strings"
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
	for name := range buildSchemaSnapshot(context.Background(), t).Resources {
		name = strings.TrimPrefix(name, "unifi_")
		// An account is a radius_user, and a setting has a spec per section.
		if name != "account" && name != "setting" && !slices.Contains(seen, name) {
			t.Errorf("%s is not checked", name)
		}
	}
	patchedSurface(t, dashboardKitSpec())
	patchedSurface(t, dohKitSpec())
	patchedSurface(t, etherLightingKitSpec())
	patchedSurface(t, globalSwitchKitSpec())
	patchedSurface(t, igmpSnoopingKitSpec())
	patchedSurface(t, ipsKitSpec())
	patchedSurface(t, ipsSuppressionKitSpec())
	patchedSurface(t, mdnsKitSpec())
	patchedSurface(t, mgmtKitSpec())
	patchedSurface(t, radioAiKitSpec())
	patchedSurface(t, usgKitSpec())
	patchedSurface(t, usgGeoKitSpec())
}

// patchedSurface checks a surface that writes through an SDK patch, where
// every field names the patch member it sets, and returns its name. It also
// refuses a nested member that is always sent and that the object lacks: an
// apply would set it to zero on the controller.
func patchedSurface[M, S any](t *testing.T, spec resourcekit.Spec[M, S]) string {
	t.Helper()
	for _, problem := range spec.PatchProblems() {
		t.Error(problem)
	}
	// An ACL rule writes its nested objects member by member.
	if spec.TypeName != "acl_rule" {
		for _, problem := range resourcekit.NestedProblems(spec) {
			t.Error(problem)
		}
	}
	return spec.TypeName
}
