package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
)

func TestOspfRouterServesTheUpgradedSchemaVersion(t *testing.T) {
	r := newOspfRouterKitResource()
	if got := servedSchemaVersion(t, r); got != 1 {
		t.Errorf("served schema version = %d, want 1; Terraform skips every upgrader "+
			"for a version it isn't told about", got)
	}
}

// v0 stored the four interface numbers as strings. go-unifi v1.117 types them
// as integers, because that's what the controller stores and sends. A stored
// value v1 can't hold -- empty, not a number, not an integer -- becomes null.
func TestOspfRouterUpgradeParsesStoredInterfaceNumbers(t *testing.T) {
	state := upgradeRawState(t, newOspfRouterKitResource(), 0, `{
		"id": "ospf-1",
		"site": "default",
		"router_id": "10.0.0.1",
		"interfaces": [
			{
				"network_id": "net-a",
				"authentication_type": "off",
				"passive_interface": false,
				"cost": "10",
				"dead_interval": "40",
				"hello_interval": "10",
				"priority": "0"
			},
			{
				"network_id": "net-b",
				"passive_interface": true,
				"cost": "",
				"dead_interval": null,
				"hello_interval": "ten",
				"priority": "1.5"
			},
			{
				"network_id": "net-c",
				"passive_interface": false
			}
		]
	}`)

	want := []map[string]types.Int64{
		{
			"cost":           types.Int64Value(10),
			"dead_interval":  types.Int64Value(40),
			"hello_interval": types.Int64Value(10),
			"priority":       types.Int64Value(0),
		},
		{
			"cost":           types.Int64Null(),
			"dead_interval":  types.Int64Null(),
			"hello_interval": types.Int64Null(),
			"priority":       types.Int64Null(),
		},
		{
			"cost":           types.Int64Null(),
			"dead_interval":  types.Int64Null(),
			"hello_interval": types.Int64Null(),
			"priority":       types.Int64Null(),
		},
	}
	for i, members := range want {
		element := path.Root("interfaces").AtListIndex(i)
		for name, expected := range members {
			var got types.Int64
			upgradedAttribute(t, state, element.AtName(name), &got)
			if !got.Equal(expected) {
				t.Errorf("interfaces[%d].%s = %s, want %s", i, name, got, expected)
			}
		}
	}

	// Members the upgrade has no business touching come through as stored.
	var networkID types.String
	upgradedAttribute(t, state, path.Root("interfaces").AtListIndex(1).AtName("network_id"), &networkID)
	if networkID.ValueString() != "net-b" {
		t.Errorf("interfaces[1].network_id = %s, want net-b", networkID)
	}
	var passive types.Bool
	upgradedAttribute(t, state, path.Root("interfaces").AtListIndex(1).AtName("passive_interface"), &passive)
	if !passive.ValueBool() {
		t.Errorf("interfaces[1].passive_interface = %s, want true", passive)
	}
}

func TestOspfRouterUpgradeKeepsNullAndEmptyInterfaceLists(t *testing.T) {
	for name, interfaces := range map[string]string{
		"null":  `null`,
		"empty": `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			state := upgradeRawState(t, newOspfRouterKitResource(), 0,
				`{"id": "ospf-2", "router_id": "10.0.0.2", "interfaces": `+interfaces+`}`)
			var got types.List
			upgradedAttribute(t, state, path.Root("interfaces"), &got)
			if name == "null" && !got.IsNull() {
				t.Errorf("interfaces = %s, want null", got)
			}
			if name == "empty" && (got.IsNull() || len(got.Elements()) != 0) {
				t.Errorf("interfaces = %s, want an empty list", got)
			}
		})
	}
}

func TestOspfRouterUpgradeIgnoresMissingRawState(t *testing.T) {
	ctx := context.Background()
	resp := &fwresource.UpgradeStateResponse{}
	newOspfRouterKitResource().UpgradeState(ctx)[0].StateUpgrader(ctx, fwresource.UpgradeStateRequest{}, resp)
	if resp.Diagnostics.HasError() || resp.DynamicValue != nil {
		t.Errorf("an upgrade with no prior state produced %v, %v", resp.DynamicValue, resp.Diagnostics)
	}
}

// A configured priority of 0 must read back as 0, not null, or every plan
// would show it changing. Only an absent member reads as null.
func TestOspfInterfaceReadKeepsAZeroPriority(t *testing.T) {
	zero := int64(0)
	ten := int64(10)
	got, diags := ospfInterfaceFromAPI(context.Background(), ui.OSPFRouterInterfaces{
		Priority: &zero,
		Cost:     &ten,
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	member := func(name string) types.Int64 {
		t.Helper()
		v, ok := got.Attributes()[name].(types.Int64)
		if !ok {
			t.Fatalf("%s is %T, want types.Int64", name, got.Attributes()[name])
		}
		return v
	}
	if p := member("priority"); p.IsNull() || p.ValueInt64() != 0 {
		t.Errorf("priority = %v, want 0", p)
	}
	if c := member("cost"); c.ValueInt64() != 10 {
		t.Errorf("cost = %v, want 10", c)
	}
	if d := member("dead_interval"); !d.IsNull() {
		t.Errorf("dead_interval = %v, want null for an absent member", d)
	}
}
