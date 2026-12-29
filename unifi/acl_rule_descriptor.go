package unifi

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_acl_rule "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_acl_rule"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

const (
	aclRuleTypeIPv4    = "IPV4"
	aclRuleProtocolAll = "ALL"
)

func aclRuleKitSpec() resourcekit.Spec[aclRuleKitModel, ui.ACLRule] {
	return resourcekit.Spec[aclRuleKitModel, ui.ACLRule]{
		TypeName: "acl_rule",
		Subject:  "ACL Rule",
		IDWire:   "_id",
		New:      func() *ui.ACLRule { return &ui.ACLRule{} },
		ID:       func(m *aclRuleKitModel) *types.String { return &m.ID },
		Site:     func(m *aclRuleKitModel) *types.String { return &m.Site },
		Timeouts: func(m *aclRuleKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(aclRuleGenFields(), []resourcekit.Field[aclRuleKitModel, ui.ACLRule]{
			// Unset, it is aclRuleAllocatingCreate's to choose.
			resourcekit.Patched(resourcekit.Int64PtrField[aclRuleKitModel, ui.ACLRule]{
				Wire:        "acl_index",
				Model:       func(m *aclRuleKitModel) *types.Int64 { return &m.RuleIndex },
				SDK:         func(s *ui.ACLRule) **int64 { return &s.ACLIndex },
				Elide:       resourcekit.KeepZero,
				OmitUnknown: true,
			}, func(p *ui.ACLRulePatch) *ui.Opt[int64] { return &p.ACLIndex }),
			resourcekit.Extend(resourcekit.Patched(resourcekit.StringField[aclRuleKitModel, ui.ACLRule]{
				Wire:  "ip_acl_protocol",
				Model: func(m *aclRuleKitModel) *types.String { return &m.Protocol },
				SDK:   func(s *ui.ACLRule) **string { return &s.IPACLProtocol },
				Elide: resourcekit.NullZero,
			}, func(p *ui.ACLRulePatch) *ui.Opt[string] { return &p.IPACLProtocol }, resourcekit.ClearDelete),
				aclRuleWriteNoProtocol, aclRuleReadNoProtocol),
			resourcekit.PatchedAs(resourcekit.ObjectField[aclRuleKitModel, ui.ACLRule, ui.ACLRuleTrafficSource]{
				Wire:      "traffic_source",
				Model:     func(m *aclRuleKitModel) *types.Object { return &m.Source },
				SDK:       func(s *ui.ACLRule) **ui.ACLRuleTrafficSource { return &s.TrafficSource },
				AttrTypes: aclRuleSourceAttrTypes,
				Encode:    aclRuleSourceToAPI,
				Decode:    aclRuleSourceFromAPI,
				Elide:     resourcekit.KeepZero,
			}, func(p *ui.ACLRulePatch) *ui.Opt[ui.ACLRuleTrafficSourcePatch] { return &p.TrafficSource }, aclRuleSourcePatch),
			resourcekit.PatchedAs(resourcekit.ObjectField[aclRuleKitModel, ui.ACLRule, ui.ACLRuleTrafficDestination]{
				Wire:      "traffic_destination",
				Model:     func(m *aclRuleKitModel) *types.Object { return &m.Destination },
				SDK:       func(s *ui.ACLRule) **ui.ACLRuleTrafficDestination { return &s.TrafficDestination },
				AttrTypes: aclRuleDestinationAttrTypes,
				Encode: func(ctx context.Context, object types.Object) (*ui.ACLRuleTrafficDestination, diag.Diagnostics) {
					side, diags := aclRuleSourceToAPI(ctx, object)
					return (*ui.ACLRuleTrafficDestination)(side), diags
				},
				Decode: func(ctx context.Context, sdk *ui.ACLRuleTrafficDestination) (types.Object, diag.Diagnostics) {
					return aclRuleSourceFromAPI(ctx, (*ui.ACLRuleTrafficSource)(sdk))
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.ACLRulePatch) *ui.Opt[ui.ACLRuleTrafficDestinationPatch] { return &p.TrafficDestination },
				func(v ui.ACLRuleTrafficDestination) ui.ACLRuleTrafficDestinationPatch {
					return ui.ACLRuleTrafficDestinationPatch(aclRuleSourcePatch(ui.ACLRuleTrafficSource(v)))
				}),
		}),
		Patch: aclRulePatchBackend(nil, nil),
		Backend: resourcekit.Backend[ui.ACLRule]{
			GetID: func(s *ui.ACLRule) string { return s.ID },
		},
	}
}

// aclRuleWriteNoProtocol spells out every protocol on an IPv4 rule, and drops
// that ALL, which state holds as null, when the rule becomes another type.
func aclRuleWriteNoProtocol(
	_ context.Context, c resourcekit.Change[aclRuleKitModel], p *ui.ACLRulePatch,
) diag.Diagnostics {
	if !c.Next.Protocol.IsNull() {
		return nil
	}
	p.IPACLProtocol = ui.Delete[string]()
	if c.Next.Type.ValueString() == aclRuleTypeIPv4 {
		p.IPACLProtocol = ui.Set(aclRuleProtocolAll)
	}
	return nil
}

func aclRuleReadNoProtocol(
	_ context.Context, s *ui.ACLRule, in resourcekit.Received[aclRuleKitModel], m *aclRuleKitModel,
) diag.Diagnostics {
	if in.Known.Protocol.IsNull() && util.OrZero(s.IPACLProtocol) == aclRuleProtocolAll {
		m.Protocol = types.StringNull()
	}
	return nil
}

func aclRuleSourceToAPI(ctx context.Context, object types.Object) (*ui.ACLRuleTrafficSource, diag.Diagnostics) {
	var m aclRuleSourceModel
	diags := object.As(ctx, &m, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	out := &ui.ACLRuleTrafficSource{Type: m.Type.ValueStringPointer(), MACMask: m.MACMask.ValueStringPointer()}
	diags.Append(m.ClientMacs.ElementsAs(ctx, &out.SpecificMACAddresses, false)...)
	diags.Append(m.NetworkIDs.ElementsAs(ctx, &out.NetworkIDs, false)...)
	diags.Append(m.IPs.ElementsAs(ctx, &out.IPsOrSubnets, false)...)
	diags.Append(m.Ports.ElementsAs(ctx, &out.Ports, false)...)
	return out, diags
}

func aclRuleSourceFromAPI(ctx context.Context, sdk *ui.ACLRuleTrafficSource) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	// An empty list matches anything on the member the type uses, and says
	// nothing on the others.
	list := func(kind string, values []string) types.List {
		if len(values) == 0 && (values == nil || util.OrZero(sdk.Type) != kind) {
			return types.ListNull(types.StringType)
		}
		value, d := types.ListValueFrom(ctx, types.StringType, values)
		diags.Append(d...)
		return value
	}
	ports, d := qosRuleList(ctx, types.Int64Type, sdk.Ports)
	diags.Append(d...)
	object, d := types.ObjectValueFrom(ctx, aclRuleSourceAttrTypes, aclRuleSourceModel{
		Type: util.StringValueOrNull(sdk.Type), MACMask: util.StringValueOrNull(sdk.MACMask),
		ClientMacs: list("CLIENT_MAC", sdk.SpecificMACAddresses),
		NetworkIDs: list("NETWORK", sdk.NetworkIDs),
		IPs:        list("IP_OR_SUBNET", sdk.IPsOrSubnets),
		Ports:      ports,
	})
	diags.Append(d...)
	return object, diags
}

func aclRuleSourcePatch(v ui.ACLRuleTrafficSource) ui.ACLRuleTrafficSourcePatch {
	// An empty list is sent: the controller refuses an enabled rule without one.
	list := func(values []string) ui.OptSlice[string] {
		if values == nil {
			return ui.DeleteSlice[string]()
		}
		return ui.SetSlice(values)
	}
	return ui.ACLRuleTrafficSourcePatch{
		Type: setOrDelete(util.OrZero(v.Type)), MACMask: setOrDelete(util.OrZero(v.MACMask)),
		SpecificMACAddresses: list(v.SpecificMACAddresses), NetworkIDs: list(v.NetworkIDs),
		IPsOrSubnets: list(v.IPsOrSubnets), Ports: setOrDeleteSlice(v.Ports),
	}
}

func aclRuleKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_acl_rule.AclRuleResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func aclRuleKitList() resourcekit.ListSpec[ui.ACLRule] {
	return resourcekit.ListSpec[ui.ACLRule]{
		ConfigSchema: resourcekit.ListSchema("ACL rules", []string{"name", "type", "action", "enabled"}),
		DisplayName: func(s *ui.ACLRule) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.ACLRule) string{
			"name":    func(s *ui.ACLRule) string { return util.OrZero(s.Name) },
			"type":    func(s *ui.ACLRule) string { return util.OrZero(s.Type) },
			"action":  func(s *ui.ACLRule) string { return util.OrZero(s.Action) },
			"enabled": func(s *ui.ACLRule) string { return strconv.FormatBool(util.OrZero(s.Enabled)) },
		},
	}
}

func aclRuleKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.ACLRule] {
	return resourcekit.Backend[ui.ACLRule]{
		Read:   client.GetACLRule,
		Delete: client.DeleteACLRule,
		List:   client.ListACLRule,
		GetID:  func(s *ui.ACLRule) string { return s.ID },
	}
}

func aclRulePatchBackend(
	client *ui.ApiClient, create func(context.Context, string, *ui.ACLRule) (*ui.ACLRule, error),
) resourcekit.Patcher[aclRuleKitModel, ui.ACLRule] {
	return resourcekit.PatchBackend[aclRuleKitModel, ui.ACLRule, ui.ACLRulePatch]{
		Create: resourcekit.CreateFrom[aclRuleKitModel, ui.ACLRule, ui.ACLRulePatch](create),
		Patch:  client.PatchACLRule,
	}
}
