package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	resource_port_forward "oddparts.dev/terraform-provider-unifi/internal/generated/resource_port_forward"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

type portForwardCustomField = resourcekit.CustomField[portForwardKitModel, ui.PortForward, ui.PortForwardPatch]

// portForwardSetMember writes a block's member unless configuration leaves it
// out, so the controller keeps what it holds.
func portForwardSetMember(to *ui.Opt[string], v types.String) {
	if !v.IsNull() && !v.IsUnknown() {
		*to = ui.Set(v.ValueString())
	}
}

func portForwardWanField() portForwardCustomField {
	return portForwardCustomField{
		Wires: []string{"pfwd_interface", "destination_ip", "dst_port"},
		Write: func(ctx context.Context, c resourcekit.Change[portForwardKitModel], p *ui.PortForwardPatch) diag.Diagnostics {
			if c.Plan.WAN.IsNull() || c.Plan.WAN.IsUnknown() {
				return nil
			}
			var wan portForwardWanModel
			diags := c.Plan.WAN.As(ctx, &wan, basetypes.ObjectAsOptions{})
			portForwardSetMember(&p.PfwdInterface, wan.Interface)
			portForwardSetMember(&p.DestinationIP, wan.IPAddress)
			// The controller refuses an empty address. "any" lifts the limit.
			if c.Prior != nil && wan.IPAddress.IsNull() && !portForwardIPAddress(c.Prior).IsNull() {
				p.DestinationIP = ui.Set(portForwardAny)
			}
			portForwardSetMember(&p.DstPort, wan.Port)
			return diags
		},
		Read: func(ctx context.Context, sdk *ui.PortForward, in resourcekit.Received[portForwardKitModel], model *portForwardKitModel) diag.Diagnostics {
			if !in.Known.WAN.IsNull() && portForwardIPAddress(&in.Known).IsNull() && util.OrZero(sdk.DestinationIP) == portForwardAny {
				unlimited := *sdk
				unlimited.DestinationIP = nil
				sdk = &unlimited
			}
			object, diags := decodePortForwardWan(ctx, sdk)
			model.WAN = object
			return diags
		},
	}
}

// portForwardAny is the address that limits nothing.
const portForwardAny = "any"

func portForwardIPAddress(m *portForwardKitModel) types.String {
	address, ok := m.WAN.Attributes()["ip_address"].(types.String)
	if !ok {
		return types.StringNull()
	}
	return address
}

func decodePortForwardWan(ctx context.Context, sdk *ui.PortForward) (types.Object, diag.Diagnostics) {
	attrTypes := portForwardWanAttrTypes
	if util.OrZero(sdk.PfwdInterface) == "" && util.OrZero(sdk.DestinationIP) == "" && util.OrZero(sdk.DstPort) == "" {
		return types.ObjectNull(attrTypes), nil
	}
	value := portForwardWanModel{
		Interface: portForwardStringOrNullValue(util.OrZero(sdk.PfwdInterface)),
		IPAddress: portForwardStringOrNullValue(util.OrZero(sdk.DestinationIP)),
		Port:      portForwardStringOrNullValue(util.OrZero(sdk.DstPort)),
	}
	return types.ObjectValueFrom(ctx, attrTypes, value)
}

func portForwardForwardField() portForwardCustomField {
	return portForwardCustomField{
		Wires: []string{"fwd", "fwd_port"},
		Write: func(ctx context.Context, c resourcekit.Change[portForwardKitModel], p *ui.PortForwardPatch) diag.Diagnostics {
			if c.Plan.Forward.IsNull() || c.Plan.Forward.IsUnknown() {
				return nil
			}
			var forward portForwardForwardModel
			diags := c.Plan.Forward.As(ctx, &forward, basetypes.ObjectAsOptions{})
			portForwardSetMember(&p.Fwd, forward.IP)
			portForwardSetMember(&p.FwdPort, forward.Port)
			return diags
		},
		Read: func(ctx context.Context, sdk *ui.PortForward, _ resourcekit.Received[portForwardKitModel], model *portForwardKitModel) diag.Diagnostics {
			object, diags := decodePortForwardForward(ctx, sdk)
			model.Forward = object
			return diags
		},
	}
}

func decodePortForwardForward(ctx context.Context, sdk *ui.PortForward) (types.Object, diag.Diagnostics) {
	attrTypes := portForwardForwardAttrTypes
	if util.OrZero(sdk.Fwd) == "" && util.OrZero(sdk.FwdPort) == "" {
		return types.ObjectNull(attrTypes), nil
	}
	value := portForwardForwardModel{
		IP:   portForwardStringOrNullValue(util.OrZero(sdk.Fwd)),
		Port: portForwardStringOrNullValue(util.OrZero(sdk.FwdPort)),
	}
	return types.ObjectValueFrom(ctx, attrTypes, value)
}

// portForwardSourceLimitingConfigured decides whether a read means the
// controller holds source limiting or is reporting its own default.
//
// A plain zero check is wrong here: the controller answers src "any" with
// limiting disabled on every rule, so treating a non-empty src as configured
// would make an omitted block plan as null and apply as an object -- "provider
// produced inconsistent result after apply".
func portForwardSourceLimitingConfigured(sdk *ui.PortForward) bool {
	return util.OrZero(sdk.SrcLimitingEnabled) ||
		util.OrZero(sdk.SrcFirewallGroupID) != "" ||
		(util.OrZero(sdk.Src) != "" && util.OrZero(sdk.Src) != portForwardAny)
}

func portForwardSourceLimitingField() portForwardCustomField {
	return portForwardCustomField{
		Wires: []string{"src", "src_limiting_enabled", "src_firewall_group_id", "src_limiting_type"},
		Write: func(ctx context.Context, c resourcekit.Change[portForwardKitModel], p *ui.PortForwardPatch) diag.Diagnostics {
			if c.Plan.SourceLimiting.IsNull() && c.Prior != nil && !c.Prior.SourceLimiting.IsNull() {
				p.Src, p.SrcLimitingEnabled = ui.Set(portForwardAny), ui.Set(false)
				return nil
			}
			if c.Plan.SourceLimiting.IsNull() || c.Plan.SourceLimiting.IsUnknown() {
				return nil
			}
			var source portForwardSourceLimitingModel
			diags := c.Plan.SourceLimiting.As(ctx, &source, basetypes.ObjectAsOptions{})
			portForwardSetMember(&p.Src, source.IP)
			portForwardSetMember(&p.SrcFirewallGroupID, source.FirewallGroupID)
			if !source.Enabled.IsNull() && !source.Enabled.IsUnknown() {
				p.SrcLimitingEnabled = ui.Set(source.Enabled.ValueBool())
			}
			// The type is inferred when the practitioner leaves it out: an explicit
			// value wins, a firewall group means firewall_group, anything else means ip.
			switch {
			case !source.Type.IsNull() && !source.Type.IsUnknown():
				p.SrcLimitingType = ui.Set(source.Type.ValueString())
			case !source.FirewallGroupID.IsNull():
				p.SrcLimitingType = ui.Set("firewall_group")
			default:
				p.SrcLimitingType = ui.Set("ip")
			}
			return diags
		},
		Read: func(ctx context.Context, sdk *ui.PortForward, in resourcekit.Received[portForwardKitModel], model *portForwardKitModel) diag.Diagnostics {
			// A rule moved from a firewall group to an address still stores the
			// group, which it no longer uses.
			// The controller cannot forget it either when the block is removed.
			removed := in.Known.SourceLimiting.IsNull() && !in.Imported && !util.OrZero(sdk.SrcLimitingEnabled)
			known, isKnown := in.Known.SourceLimiting.Attributes()["firewall_group_id"]
			if removed || isKnown && known.IsNull() && util.OrZero(sdk.SrcLimitingType) == "ip" {
				unused := *sdk
				unused.SrcFirewallGroupID = new("")
				sdk = &unused
			}
			object, diags := decodePortForwardSourceLimiting(ctx, sdk)
			model.SourceLimiting = object
			return diags
		},
	}
}

func decodePortForwardSourceLimiting(ctx context.Context, sdk *ui.PortForward) (types.Object, diag.Diagnostics) {
	attrTypes := portForwardSourceLimitingAttrTypes
	if !portForwardSourceLimitingConfigured(sdk) {
		return types.ObjectNull(attrTypes), nil
	}
	value := portForwardSourceLimitingModel{
		IP:              portForwardStringOrNullValue(util.OrZero(sdk.Src)),
		FirewallGroupID: portForwardStringOrNullValue(util.OrZero(sdk.SrcFirewallGroupID)),
		Enabled:         types.BoolValue(util.OrZero(sdk.SrcLimitingEnabled)),
		Type:            portForwardStringOrNullValue(util.OrZero(sdk.SrcLimitingType)),
	}
	return types.ObjectValueFrom(ctx, attrTypes, value)
}

func portForwardStringOrNullValue(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

func portForwardKitSpec() resourcekit.Spec[portForwardKitModel, ui.PortForward] {
	return resourcekit.Spec[portForwardKitModel, ui.PortForward]{
		TypeName: "port_forward",
		Subject:  "Port Forward",
		New:      func() *ui.PortForward { return &ui.PortForward{} },
		ID:       func(m *portForwardKitModel) *types.String { return &m.ID },
		Site:     func(m *portForwardKitModel) *types.String { return &m.Site },
		Timeouts: func(m *portForwardKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(portForwardGenFields(), []resourcekit.Field[portForwardKitModel, ui.PortForward]{
			// destination_ip (singular, in wan) and destination_ips (plural, the
			// separate multi-WAN list below) are easy to confuse.
			portForwardWanField(),
			portForwardForwardField(),
			portForwardSourceLimitingField(),
			resourcekit.PatchedSlice(resourcekit.ObjectListField[portForwardKitModel, ui.PortForward, ui.PortForwardDestinationIPs]{
				Wire:      "destination_ips",
				Model:     func(m *portForwardKitModel) *types.List { return &m.DestinationIPs },
				SDK:       func(s *ui.PortForward) *[]ui.PortForwardDestinationIPs { return &s.DestinationIPs },
				AttrTypes: portForwardDestinationIpsAttrTypes,
				Elide:     resourcekit.NullZero,
				Encode: func(ctx context.Context, object types.Object) (ui.PortForwardDestinationIPs, diag.Diagnostics) {
					var diags diag.Diagnostics
					var element portForwardDestinationIpsModel
					diags.Append(object.As(ctx, &element, basetypes.ObjectAsOptions{})...)
					return ui.PortForwardDestinationIPs{
						DestinationIP: new(element.DestinationIP.ValueString()),
						Interface:     new(element.Interface.ValueString()),
					}, diags
				},
				Decode: func(ctx context.Context, element ui.PortForwardDestinationIPs) (types.Object, diag.Diagnostics) {
					value := portForwardDestinationIpsModel{
						DestinationIP: portForwardStringOrNullValue(util.OrZero(element.DestinationIP)),
						Interface:     portForwardStringOrNullValue(util.OrZero(element.Interface)),
					}
					return types.ObjectValueFrom(ctx, portForwardDestinationIpsAttrTypes, value)
				},
			}, func(p *ui.PortForwardPatch) *ui.OptSlice[ui.PortForwardDestinationIPs] { return &p.DestinationIPs }, resourcekit.ClearZero),
		}),
		Patch: portForwardPatchBackend(nil),
	}
}

func portForwardKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_port_forward.PortForwardResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

func portForwardKitList() resourcekit.ListSpec[ui.PortForward] {
	return resourcekit.ListSpec[ui.PortForward]{
		ConfigSchema: resourcekit.ListSchema("port forwarding rules", []string{"name", "enabled"}),
		DisplayName: func(s *ui.PortForward) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.PortForward) string{
			"name": func(s *ui.PortForward) string { return util.OrZero(s.Name) },
			"enabled": func(s *ui.PortForward) string {
				if util.OrZero(s.Enabled) {
					return "true"
				}
				return "false"
			},
		},
	}
}

func portForwardKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.PortForward] {
	return resourcekit.Backend[ui.PortForward]{
		Read: func(ctx context.Context, site, id string) (*ui.PortForward, error) {
			return client.GetPortForward(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeletePortForward(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.PortForward, error) {
			return client.ListPortForward(ctx, site)
		},
		GetID: func(s *ui.PortForward) string { return s.ID },
	}
}

func portForwardPatchBackend(client *ui.ApiClient) resourcekit.Patcher[portForwardKitModel, ui.PortForward] {
	return resourcekit.PatchBackend[portForwardKitModel, ui.PortForward, ui.PortForwardPatch]{
		Create: resourcekit.CreateFrom[portForwardKitModel, ui.PortForward, ui.PortForwardPatch](client.CreatePortForward),
		Patch: keepingV1(client, "portforward", client.PatchPortForward, client.GetPortForward, keepRules{
			"destination_ips": {by: "interface"},
		}),
	}
}
