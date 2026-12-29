package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A configured value must reach the controller, a false included, and an unset
// one must stay out of the request.
func TestDevicePatchHoldsOnlyWhatIsPlanned(t *testing.T) {
	for wire, plan := range map[string]deviceKitModel{
		"mgmt_network_id":      {MgmtNetworkID: types.StringValue("net-mgmt")},
		"switch_vlan_enabled":  {SwitchVLANEnabled: types.BoolValue(false)},
		"mesh_sta_vap_enabled": {MeshStaVapEnabled: types.BoolValue(true)},
	} {
		body, diags := deviceKitSpec().PatchBody(t.Context(), &plan, nil)
		if _, sent := body[wire]; diags.HasError() || !sent || len(body) != 1 {
			t.Errorf("the patch is %v, want only %s: %v", body, wire, diags)
		}
	}
	if body, diags := deviceKitSpec().PatchBody(t.Context(), &deviceKitModel{}, nil); diags.HasError() || len(body) != 0 {
		t.Errorf("an empty plan writes %v: %v", body, diags)
	}
}
