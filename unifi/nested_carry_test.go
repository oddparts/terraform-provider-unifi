package unifi

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_content_filtering "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_content_filtering"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_policy"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_nat"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_ospf_router"
	ui "oddparts.dev/go-unifi/unifi"
)

// The encoders for nested objects write the whole object, because a mask
// names top-level keys only. A member the configuration leaves out is
// unknown in the plan unless its schema carries it over from state, and an
// encoder reading an unknown sends a zero, clearing whatever the controller
// held. These tests plan each Computed-only member through the served
// schema's own plan modifiers, the way the framework does when the
// configuration omits it, then encode the plan and require the prior value
// on the wire.

// plannedFromPrior runs an attribute's plan modifiers as the framework does
// for a Computed member the configuration leaves out: the plan starts
// unknown, configuration is null, and state holds prior.
func plannedFromPrior(t *testing.T, attribute schema.Attribute, prior attr.Value) attr.Value {
	t.Helper()
	ctx := context.Background()
	switch a := attribute.(type) {
	case schema.StringAttribute:
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		for _, m := range a.PlanModifiers {
			m.PlanModifyString(ctx, planmodifier.StringRequest{
				StateValue: checkedAs[types.String](t, prior), PlanValue: resp.PlanValue, ConfigValue: types.StringNull(),
			}, resp)
		}
		return resp.PlanValue
	case schema.BoolAttribute:
		resp := &planmodifier.BoolResponse{PlanValue: types.BoolUnknown()}
		for _, m := range a.PlanModifiers {
			m.PlanModifyBool(ctx, planmodifier.BoolRequest{
				StateValue: checkedAs[types.Bool](t, prior), PlanValue: resp.PlanValue, ConfigValue: types.BoolNull(),
			}, resp)
		}
		return resp.PlanValue
	case schema.ListAttribute:
		resp := &planmodifier.ListResponse{PlanValue: types.ListUnknown(a.ElementType)}
		for _, m := range a.PlanModifiers {
			m.PlanModifyList(ctx, planmodifier.ListRequest{
				StateValue: checkedAs[types.List](t, prior), PlanValue: resp.PlanValue, ConfigValue: types.ListNull(a.ElementType),
			}, resp)
		}
		return resp.PlanValue
	case schema.ListNestedAttribute:
		elementType := a.NestedObject.Type()
		resp := &planmodifier.ListResponse{PlanValue: types.ListUnknown(elementType)}
		for _, m := range a.PlanModifiers {
			m.PlanModifyList(ctx, planmodifier.ListRequest{
				StateValue: checkedAs[types.List](t, prior), PlanValue: resp.PlanValue, ConfigValue: types.ListNull(elementType),
			}, resp)
		}
		return resp.PlanValue
	}
	t.Fatalf("plannedFromPrior: no plan path for %T", attribute)
	return nil
}

// planWithPrior builds a planned object: configured members from config, and
// every member config leaves out planned from prior through the schema.
func planWithPrior(
	t *testing.T,
	members map[string]schema.Attribute,
	attrTypes map[string]attr.Type,
	prior types.Object,
	config map[string]attr.Value,
) types.Object {
	t.Helper()
	values := map[string]attr.Value{}
	for name := range attrTypes {
		if value, ok := config[name]; ok {
			values[name] = value
			continue
		}
		values[name] = plannedFromPrior(t, members[name], prior.Attributes()[name])
	}
	object, diags := types.ObjectValue(attrTypes, values)
	if diags.HasError() {
		t.Fatalf("build the planned object: %v", diags)
	}
	return object
}

// A content filtering schedule whose dates and times were set in the
// controller's UI keeps them through an update that changes only the mode.
func TestContentFilteringScheduleUpdateKeepsComputedOnlyMembers(t *testing.T) {
	ctx := context.Background()
	timeAllDay := true
	stored := &ui.ContentFilteringSchedule{
		Mode: "CUSTOM", Date: "2026-12-24", DateStart: "2026-12-01", DateEnd: "2026-12-31",
		RepeatOnDays: []string{"mon", "fri"}, TimeAllDay: timeAllDay,
		TimeRangeStart: "08:00", TimeRangeEnd: "17:00",
	}
	prior, diags := contentFilteringScheduleFromAPI(ctx, stored)
	if diags.HasError() {
		t.Fatalf("decode: %v", diags)
	}
	members := checkedAs[schema.SingleNestedAttribute](t,
		resource_content_filtering.ContentFilteringResourceSchema(ctx).Attributes["schedule"]).Attributes
	plan := planWithPrior(t, members, contentFilteringScheduleAttrTypes, prior,
		map[string]attr.Value{"mode": types.StringValue("EVERY_WEEK")})

	sent, diags := contentFilteringScheduleToAPI(ctx, plan)
	if diags.HasError() {
		t.Fatalf("encode: %v", diags)
	}
	want := *stored
	want.Mode = "EVERY_WEEK"
	if sent.Date != want.Date || sent.DateStart != want.DateStart || sent.DateEnd != want.DateEnd ||
		sent.TimeRangeStart != want.TimeRangeStart || sent.TimeRangeEnd != want.TimeRangeEnd ||
		sent.TimeAllDay != want.TimeAllDay || sent.Mode != want.Mode ||
		len(sent.RepeatOnDays) != 2 {
		t.Errorf("sent %+v, want %+v", *sent, want)
	}
}

// A NAT filter's address_matching_type, set in the controller's UI, survives
// an update that changes only the filter's port.
func TestNatFilterUpdateKeepsAddressMatchingType(t *testing.T) {
	ctx := context.Background()
	prior, diags := natFilterObjectFrom(ctx, natFilterValues{
		Address: "192.0.2.1", AddressMatchingType: "INTERFACE_ADDRESS", FilterType: "ADDRESS_AND_PORT", Port: "80",
	})
	if diags.HasError() {
		t.Fatalf("decode: %v", diags)
	}
	attributes := resource_nat.NatResourceSchema(ctx).Attributes
	for _, side := range []string{"source_filter", "destination_filter"} {
		t.Run(side, func(t *testing.T) {
			members := checkedAs[schema.SingleNestedAttribute](t, attributes[side]).Attributes
			config := map[string]attr.Value{}
			for name, value := range prior.Attributes() {
				config[name] = value
			}
			delete(config, "address_matching_type")
			config["port"] = types.StringValue("8080")
			plan := planWithPrior(t, members, natFilterModel{}.AttributeTypes(), prior, config)

			model := natKitModel{SourceFilter: plan, DestinationFilter: plan}
			sdk, diags := natKitSpec().ToSDK(ctx, &model)
			if diags.HasError() {
				t.Fatalf("encode: %v", diags)
			}
			got := sdk.SourceFilter.AddressMatchingType
			if side == "destination_filter" {
				got = sdk.DestinationFilter.AddressMatchingType
			}
			if got != "INTERFACE_ADDRESS" {
				t.Errorf("address_matching_type sent as %q, want the prior INTERFACE_ADDRESS", got)
			}
		})
	}
}

// An OSPF interface's authentication keys, set in the controller's UI,
// survive an update that changes only the interfaces' cost, and stay with
// their network when the list is reordered. Each planned element is planned
// through the served schema against the prior element at the same position,
// as Terraform pairs list elements; the keys must still reach the interface
// serving their network.
func TestOspfInterfaceUpdateKeepsAuthenticationKeys(t *testing.T) {
	ctx := context.Background()
	members := checkedAs[schema.ListNestedAttribute](t,
		resource_ospf_router.OspfRouterResourceSchema(ctx).Attributes["interfaces"]).NestedObject.Attributes
	elementType := types.ObjectType{AttrTypes: ospfRouterInterfacesAttrTypes}

	stored := func(network, plain string, keyID int64, key string) types.Object {
		cost := int64(10)
		object, diags := ospfInterfaceFromAPI(ctx, ui.OSPFRouterInterfaces{
			NetworkID: network, AuthenticationType: "md5", Cost: &cost,
			Md5AuthenticationKeys:      []ui.OSPFRouterMd5AuthenticationKeys{{ID: &keyID, Key: key}},
			PlainTextAuthenticationKey: plain,
		})
		if diags.HasError() {
			t.Fatalf("decode: %v", diags)
		}
		return object
	}
	priorA := stored("net-a", "plain-a", 1, "md5-a")
	priorB := stored("net-b", "plain-b", 2, "md5-b")
	prior := ospfRouterKitModel{Interfaces: types.ListValueMust(elementType, []attr.Value{priorA, priorB})}

	// planned configures every member but the keys, from the interface it
	// stands for, against the prior element at its position.
	planned := func(configured, positional types.Object) attr.Value {
		config := map[string]attr.Value{}
		for name, value := range configured.Attributes() {
			config[name] = value
		}
		delete(config, "md5_authentication_keys")
		delete(config, "plain_text_authentication_key")
		config["cost"] = types.Int64Value(20)
		return planWithPrior(t, members, ospfRouterInterfacesAttrTypes, positional, config)
	}

	tests := map[string][]attr.Value{
		"same order": {planned(priorA, priorA), planned(priorB, priorB)},
		"reordered":  {planned(priorB, priorA), planned(priorA, priorB)},
	}
	want := map[string]struct {
		plain string
		id    int64
		key   string
	}{"net-a": {"plain-a", 1, "md5-a"}, "net-b": {"plain-b", 2, "md5-b"}}
	for name, elements := range tests {
		t.Run(name, func(t *testing.T) {
			spec := ospfRouterKitSpec()
			effective := ospfRouterKitModel{Interfaces: types.ListValueMust(elementType, elements)}
			sdk, diags := spec.ToSDK(ctx, &effective)
			if diags.HasError() {
				t.Fatalf("encode: %v", diags)
			}
			if diags := spec.BeforeSend(ctx, &effective, &effective, prior, sdk, nil); diags.HasError() {
				t.Fatalf("BeforeSend: %v", diags)
			}
			for _, sent := range sdk.Interfaces {
				w := want[sent.NetworkID]
				if sent.PlainTextAuthenticationKey != w.plain {
					t.Errorf("%s: plain_text_authentication_key sent as %q, want %q",
						sent.NetworkID, sent.PlainTextAuthenticationKey, w.plain)
				}
				if len(sent.Md5AuthenticationKeys) != 1 || sent.Md5AuthenticationKeys[0].Key != w.key ||
					sent.Md5AuthenticationKeys[0].ID == nil || *sent.Md5AuthenticationKeys[0].ID != w.id {
					t.Errorf("%s: md5_authentication_keys sent as %+v, want key %d %q",
						sent.NetworkID, sent.Md5AuthenticationKeys, w.id, w.key)
				}
				if sent.Cost == nil || *sent.Cost != 20 {
					t.Errorf("%s: cost sent as %v, want the configured 20", sent.NetworkID, sent.Cost)
				}
			}
		})
	}

	// An interface whose network had no stored interface carries nothing.
	t.Run("new network", func(t *testing.T) {
		spec := ospfRouterKitSpec()
		fresh := stored("net-c", "", 3, "")
		effective := ospfRouterKitModel{Interfaces: types.ListValueMust(elementType,
			[]attr.Value{planned(fresh, priorA)})}
		sdk, diags := spec.ToSDK(ctx, &effective)
		if diags.HasError() {
			t.Fatalf("encode: %v", diags)
		}
		if diags := spec.BeforeSend(ctx, &effective, &effective, prior, sdk, nil); diags.HasError() {
			t.Fatalf("BeforeSend: %v", diags)
		}
		sent := sdk.Interfaces[0]
		if sent.PlainTextAuthenticationKey != "" || len(sent.Md5AuthenticationKeys) != 0 {
			t.Errorf("net-c carried %q and %+v, want nothing", sent.PlainTextAuthenticationKey, sent.Md5AuthenticationKeys)
		}
	})
}

// A firewall policy endpoint's v1.117 members, set in the controller's UI,
// survive an update that changes only the endpoint's port.
func TestFirewallPolicyEndpointUpdateKeepsComputedOnlyMembers(t *testing.T) {
	ctx := context.Background()
	attributes := resource_firewall_policy.FirewallPolicyResourceSchema(ctx).Attributes

	source := &ui.FirewallPolicySource{
		ZoneID: "z1", MatchingTarget: "IP", MatchingTargetType: "SPECIFIC", PortMatchingType: "SPECIFIC", Port: "80",
		MAC: "00:11:22:33:44:55", MACs: []string{"00:11:22:33:44:66"}, MACGroupID: "macgroup",
		Regions: []string{"NZ"}, RADIUSUserIDs: []string{"radius"}, UlpUserIDs: []string{"ulp"},
		UlpUserGroupIDs: []string{"ulpgroup"}, WireguardUserIDs: []string{"wg"},
		Iid: "iid-1", MatchOppositeIid: true,
	}
	destination := &ui.FirewallPolicyDestination{
		ZoneID: "z2", MatchingTarget: "WEB", MatchingTargetType: "SPECIFIC", PortMatchingType: "SPECIFIC", Port: "80",
		Regions: []string{"AU"}, WebGroupID: "webgroup", WebMatchingType: "CUSTOM",
		Iid: "iid-2", MatchOppositeIid: true,
	}
	configured := map[string]bool{
		"zone_id": true, "matching_target": true, "port_matching_type": true, "port": true,
	}
	plan := func(t *testing.T, side string, prior types.Object, attrTypes map[string]attr.Type) types.Object {
		t.Helper()
		config := map[string]attr.Value{}
		for name, value := range prior.Attributes() {
			if configured[name] {
				config[name] = value
				continue
			}
			// Every other member is left out of configuration. One with no
			// plan modifier (an Optional member) plans null, as Terraform
			// plans an unset Optional attribute.
			member := checkedAs[schema.SingleNestedAttribute](t, attributes[side]).Attributes[name]
			if !member.IsComputed() {
				config[name] = nullOf(t, attrTypes[name])
			}
		}
		config["port"] = types.StringValue("8080")
		return planWithPrior(t, checkedAs[schema.SingleNestedAttribute](t, attributes[side]).Attributes, attrTypes, prior, config)
	}

	t.Run("source", func(t *testing.T) {
		prior, diags := firewallPolicySourceField().Decode(ctx, source)
		if diags.HasError() {
			t.Fatalf("decode: %v", diags)
		}
		sent, diags := firewallPolicySourceField().Encode(ctx, plan(t, "source", prior, firewallPolicySourceAttrTypes()))
		if diags.HasError() {
			t.Fatalf("encode: %v", diags)
		}
		want := *source
		want.Port = "8080"
		if !reflect.DeepEqual(*sent, want) {
			t.Errorf("sent\n%+v\nwant\n%+v", *sent, want)
		}
	})
	t.Run("destination", func(t *testing.T) {
		prior, diags := firewallPolicyDestinationField().Decode(ctx, destination)
		if diags.HasError() {
			t.Fatalf("decode: %v", diags)
		}
		sent, diags := firewallPolicyDestinationField().Encode(ctx, plan(t, "destination", prior, firewallPolicyDestinationAttrTypes()))
		if diags.HasError() {
			t.Fatalf("encode: %v", diags)
		}
		want := *destination
		want.Port = "8080"
		if !reflect.DeepEqual(*sent, want) {
			t.Errorf("sent\n%+v\nwant\n%+v", *sent, want)
		}
	})
}

// checkedAs asserts value's type, failing the test rather than panicking.
func checkedAs[T any](t *testing.T, value any) T {
	t.Helper()
	out, ok := value.(T)
	if !ok {
		t.Fatalf("%T is not a %T", value, out)
	}
	return out
}
