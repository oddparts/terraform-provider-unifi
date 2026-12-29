package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	resource_vpn_server "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_server"
)

// openVPNIssuedMembers are the openvpn members the controller issues and the
// practitioner never sets.
var openVPNIssuedMembers = []string{
	"auth_key", "ca_crt", "ca_key", "dh_key",
	"server_crt", "server_key", "shared_client_crt", "shared_client_key",
}

// planOpenVPNMember runs one openvpn member's plan modifiers the way the
// framework does on an update: the config leaves the member out, so the
// framework has already marked it unknown before the modifiers run.
func planOpenVPNMember(t *testing.T, member string, prior types.String) types.String {
	t.Helper()
	ctx := context.Background()
	built := resource_vpn_server.VpnServerResourceSchema(ctx)
	openvpn, ok := built.Attributes["openvpn"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("openvpn is %T, not a single nested attribute", built.Attributes["openvpn"])
	}
	attribute, ok := openvpn.Attributes[member].(schema.StringAttribute)
	if !ok {
		t.Fatalf("openvpn.%s is %T, not a string attribute", member, openvpn.Attributes[member])
	}
	if !attribute.Computed || attribute.Optional {
		t.Fatalf("openvpn.%s is no longer computed-only; this test's premise is gone", member)
	}

	// Only whether the whole resource has state matters to the modifiers, so
	// a non-null stand-in is enough to make this an update.
	existing := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}},
		map[string]tftypes.Value{})
	req := planmodifier.StringRequest{
		State:       tfsdk.State{Raw: existing},
		Plan:        tfsdk.Plan{Raw: existing},
		ConfigValue: types.StringNull(),
		StateValue:  prior,
		PlanValue:   types.StringUnknown(),
	}
	resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyString(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("openvpn.%s plan modifier: %v", member, resp.Diagnostics)
		}
		req.PlanValue = resp.PlanValue
	}
	return resp.PlanValue
}

// TestVPNServerOpenVPNUpdateLeavesAnUnissuedKeyUnknown covers an update to a
// server whose state holds no value for some controller-issued member. The
// plan must leave that member unknown: planning it null promises Terraform
// the member stays null, and the update's response, which the kit lets fill
// whatever the plan left null, then breaks that promise as soon as the
// controller returns the material. Terraform reports that as an inconsistent
// result for the whole openvpn block, since the block holds sensitive values.
func TestVPNServerOpenVPNUpdateLeavesAnUnissuedKeyUnknown(t *testing.T) {
	for _, member := range openVPNIssuedMembers {
		if got := planOpenVPNMember(t, member, types.StringNull()); !got.IsUnknown() {
			t.Errorf("openvpn.%s with no value in state plans as %v; want unknown, so the "+
				"controller's value can arrive on apply", member, got)
		}
	}
}

// TestVPNServerOpenVPNUpdateKeepsAnIssuedKey is the other direction, and the
// behaviour a controller that returns every key has always had: a value in
// state is carried into the plan unchanged.
func TestVPNServerOpenVPNUpdateKeepsAnIssuedKey(t *testing.T) {
	for _, member := range openVPNIssuedMembers {
		held := types.StringValue("issued-" + member)
		if got := planOpenVPNMember(t, member, held); !got.Equal(held) {
			t.Errorf("openvpn.%s plans as %v; want the state's %v", member, got, held)
		}
	}
}
