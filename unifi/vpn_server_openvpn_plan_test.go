package unifi

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	resource_vpn_server "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_server"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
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

// TestVPNServerOpenVPNUpdateResultMatchesANullPlan pins the half of the seam
// the plan relies on: the kit's merge keeps the response's value for a member
// the plan left null or unknown, so a null plan member cannot survive an apply
// whose response carries the key.
func TestVPNServerOpenVPNUpdateResultMatchesANullPlan(t *testing.T) {
	field := vpnServerOpenVPNField(t)
	issued := func(caKey attr.Value) types.Object {
		values := map[string]attr.Value{
			"port":              types.Int64Value(1195),
			"mode":              types.StringValue("server"),
			"encryption_cipher": types.StringValue("AES_256_CBC"),
		}
		for _, member := range openVPNIssuedMembers {
			values[member] = types.StringValue("issued-" + member)
		}
		values["ca_key"] = caKey
		object, diags := types.ObjectValue(vpnServerOpenVPNModel{}.AttributeTypes(), values)
		if diags.HasError() {
			t.Fatalf("build the openvpn object: %v", diags)
		}
		return object
	}

	plan := vpnServerKitModel{Openvpn: issued(types.StringNull())}
	state := vpnServerKitModel{Openvpn: issued(types.StringValue("issued-ca_key"))}
	field.CopyPlanToState(&plan, &state)

	got := state.Openvpn.Attributes()["ca_key"]
	if got.IsNull() {
		t.Fatal("the merge copied a null plan member over the response; the plan " +
			"tests above guard a hazard that no longer exists, so revisit them")
	}
}

func vpnServerOpenVPNField(t *testing.T) resourcekit.ScatteredObjectField[vpnServerKitModel, ui.Network] {
	t.Helper()
	for _, field := range vpnServerKitSpec().Fields {
		scattered, ok := field.(resourcekit.ScatteredObjectField[vpnServerKitModel, ui.Network])
		if ok && slices.Contains(scattered.Wires, "x_ca_key") {
			return scattered
		}
	}
	t.Fatal("no vpn_server field writes x_ca_key")
	return resourcekit.ScatteredObjectField[vpnServerKitModel, ui.Network]{}
}
