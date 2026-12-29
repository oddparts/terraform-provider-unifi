package unifi

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_wan "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wan"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// wanPriorKnown reports whether a nested object held a value before this
// read. An unknown prior is a create in flight, which the hand resource's
// fresh-model read treated the same as no state at all.
func wanPriorKnown(prior types.Object) bool {
	return !prior.IsNull() && !prior.IsUnknown()
}

// wanPriorMembers seeds target from prior when prior is known, mirroring the
// hand networkToModel's merge: a member the controller omits keeps what state
// held rather than resetting to null. Unknown members are resolved to null
// first -- see wanResolveUnknowns.
func wanPriorMembers(
	ctx context.Context,
	diags *diag.Diagnostics,
	prior types.Object,
	target any,
) {
	if !wanPriorKnown(prior) {
		return
	}
	diags.Append(wanResolveUnknowns(ctx, diags, prior).As(ctx, target, basetypes.ObjectAsOptions{})...)
}

// wanResolveUnknowns resolves prior's unknown members to null before a
// Decode merges from it. On create, prior is the PLAN's object, and an
// Optional+Computed member the configuration omits arrives unknown; if the
// controller's response then omits the wire too, the member would leave
// Decode still unknown, and Terraform refuses an unknown after apply. The
// hand networkToModel never saw the case because its create-path seed was a
// fresh, all-null model.
func wanResolveUnknowns(
	ctx context.Context,
	diags *diag.Diagnostics,
	prior types.Object,
) types.Object {
	attrTypes := prior.AttributeTypes(ctx)
	values := prior.Attributes()
	resolved := make(map[string]attr.Value, len(values))
	changed := false
	for name, value := range values {
		if !value.IsUnknown() {
			resolved[name] = value
			continue
		}
		null, ok := wanNullOf(attrTypes[name])
		if !ok {
			// Loud rather than passed through: an unresolved unknown fails
			// the apply anyway, but with a message blaming Terraform.
			diags.AddError("Decoding a WAN object",
				"member "+name+" has a type wanNullOf does not cover, so its unknown "+
					"value cannot be resolved to null")
			return prior
		}
		resolved[name] = null
		changed = true
	}
	if !changed {
		return prior
	}
	object, d := types.ObjectValue(attrTypes, resolved)
	diags.Append(d...)
	if d.HasError() {
		return prior
	}
	return object
}

// wanNullOf builds the null value of one member type. The switch covers
// every member type wan's objects declare; a new kind landing past it is
// reported by wanResolveUnknowns rather than silently left unknown.
func wanNullOf(typ attr.Type) (attr.Value, bool) {
	switch concrete := typ.(type) {
	case basetypes.BoolType:
		return types.BoolNull(), true
	case basetypes.Int64Type:
		return types.Int64Null(), true
	case basetypes.StringType:
		return types.StringNull(), true
	case types.ListType:
		return types.ListNull(concrete.ElemType), true
	}
	return nil, false
}

func wanKitSpec() resourcekit.Spec[wanKitModel, ui.Network] {
	vlan := func(m *wanKitModel) *types.Object { return &m.VLAN }
	egressQoS := func(m *wanKitModel) *types.Object { return &m.EgressQoS }
	dns := func(m *wanKitModel) *types.Object { return &m.DNS }
	dhcp := func(m *wanKitModel) *types.Object { return &m.DHCP }
	dhcpv6 := func(m *wanKitModel) *types.Object { return &m.DHCPv6 }
	smartq := func(m *wanKitModel) *types.Object { return &m.Smartq }
	upnp := func(m *wanKitModel) *types.Object { return &m.UPnP }
	loadBalance := func(m *wanKitModel) *types.Object { return &m.LoadBalance }
	igmpProxy := func(m *wanKitModel) *types.Object { return &m.IGMPProxy }
	providerCapabilities := func(m *wanKitModel) *types.Object { return &m.ProviderCapabilities }
	return resourcekit.Spec[wanKitModel, ui.Network]{
		TypeName: "wan",
		Subject:  "WAN Network",
		New:      func() *ui.Network { return &ui.Network{Purpose: new(ui.PurposeWAN)} },
		ID:       func(m *wanKitModel) *types.String { return &m.ID },
		Site:     func(m *wanKitModel) *types.String { return &m.Site },
		Timeouts: func(m *wanKitModel) *timeouts.Value { return &m.Timeouts },
		// The hand resource imported by name ("name=WAN" or any non-24-hex
		// handle); Spec.Name and Backend.ReadByName keep both forms.
		Name: func(m *wanKitModel) *types.String { return &m.Name },

		Patch: wanPatchBackend(nil),

		Fields: resourcekit.Override(wanGenFields(), []resourcekit.Field[wanKitModel, ui.Network]{
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_networkgroup", "attr_hidden_id", "purpose"},
				Write: wanWriteGroup, Read: wanReadGroup,
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"mac_override_enabled", "single_network_lan"},
				Write: wanWriteLANOptions, Read: wanReadLANOptions,
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_dslite_remote_host", "wan_dslite_remote_host_auto"},
				Write: wanWriteDsliteHost, Read: wanReadDsliteHost,
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_vlan_enabled", "wan_vlan"},
				Write: wanWriteBlock(vlan, wanWriteVLAN), Read: wanReadBlock(vlan, decodeWANVLAN),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_egress_qos_enabled", "wan_egress_qos"},
				Write: wanWriteBlock(egressQoS, wanWriteEgressQoS), Read: wanReadBlock(egressQoS, decodeWANEgressQOS),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_dns1", "wan_dns2", "wan_ipv6_dns1", "wan_ipv6_dns2", "wan_dns_preference", "wan_ipv6_dns_preference"},
				Write: wanWriteBlock(dns, wanWriteDNS), Read: wanReadBlock(dns, decodeWANDNS),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_dhcp_cos", "wan_dhcp_options"},
				Write: wanWriteBlock(dhcp, wanWriteDHCP), Read: wanReadBlock(dhcp, decodeWANDHCP),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_dhcpv6_cos", "wan_dhcpv6_pd_size", "wan_dhcpv6_pd_size_auto", "wan_dhcpv6_options", "ipv6_wan_delegation_type"},
				Write: wanWriteBlock(dhcpv6, wanWriteDHCPv6), Read: wanReadBlock(dhcpv6, decodeWANDHCPv6),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_smartq_enabled", "wan_smartq_up_rate", "wan_smartq_down_rate"},
				Write: wanWriteBlock(smartq, wanWriteSmartQ), Read: wanReadBlock(smartq, decodeWANSmartQ),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"upnp_enabled", "upnp_wan_interface", "upnp_nat_pmp_enabled", "upnp_secure_mode"},
				Write: wanWriteBlock(upnp, wanWriteUPnP), Read: wanReadBlock(upnp, decodeWANUPnP),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_load_balance_type", "wan_load_balance_weight", "wan_failover_priority"},
				Write: wanWriteBlock(loadBalance, wanWriteLoadBalance), Read: wanReadBlock(loadBalance, decodeWANLoadBalance),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"igmp_proxy_for", "igmp_proxy_upstream"},
				Write: wanWriteBlock(igmpProxy, wanWriteIGMPProxy), Read: wanReadBlock(igmpProxy, decodeWANIGMPProxy),
			},
			resourcekit.CustomField[wanKitModel, ui.Network, wanPatch]{
				Wires: []string{"wan_provider_capabilities"},
				Write: wanWriteBlock(providerCapabilities, wanWriteProviderCapabilities), Read: wanReadBlock(providerCapabilities, decodeWANProviderCapabilities),
			},
		}),

		// Seeded so ToModel doesn't nil-dereference: Configure replaces the
		// whole Backend, so a test binary that never calls it would panic
		// here otherwise.
		Backend: resourcekit.Backend[ui.Network]{
			GetID: func(s *ui.Network) string { return s.ID },
			SetID: func(s *ui.Network, id string) { s.ID = id },
		},
	}
}

func wanKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_wan.WanResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         3,
		IdentityVersion: 3,
		Rewrite:         communityWAN,
	}
}

func wanKitList() resourcekit.ListSpec[ui.Network] {
	return resourcekit.ListSpec[ui.Network]{
		ConfigSchema: resourcekit.ListSchema("WAN networks", []string{"name"}),
		DisplayName: func(s *ui.Network) string {
			if s.Name != nil && *s.Name != "" {
				return *s.Name
			}
			return s.ID
		},
		Filters: map[string]func(*ui.Network) string{
			"name": func(s *ui.Network) string {
				if s.Name == nil {
					return ""
				}
				return *s.Name
			},
		},
	}
}

func wanKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return client.GetNetwork(ctx, site, id)
		},
		ReadByName: func(ctx context.Context, site, name string) (*ui.Network, error) {
			return client.GetNetworkByName(ctx, site, name)
		},
		// Delete's body carries the name, which the kit's Delete signature
		// doesn't pass, so this reads the object for it. A controller refuses
		// to delete a WAN outright ("NoDelete"); the hand resource dropped it
		// from state and left the controller alone, and so does this. Only a
		// WAN this resource created gets here: wanKitResource.Delete releases
		// an adopted one before the kit runs.
		Delete: func(ctx context.Context, site, id string) error {
			existing, err := client.GetNetwork(ctx, site, id)
			if err != nil {
				return err
			}
			name := ""
			if existing.Name != nil {
				name = *existing.Name
			}
			err = client.DeleteNetwork(ctx, site, id, name)
			if err != nil && strings.Contains(err.Error(), "NoDelete") {
				return nil
			}
			return err
		},
		// One networkconf endpoint serves all seven purposes; without the
		// filter a WAN list would return corporate LANs as well. The group
		// check matches the hand List, which skipped a WAN-purposed document
		// with no interface behind it.
		List: func(ctx context.Context, site string) ([]ui.Network, error) {
			all, err := client.ListNetwork(ctx, site)
			if err != nil {
				return nil, err
			}
			out := make([]ui.Network, 0, len(all))
			for _, n := range all {
				if util.OrZero(n.Purpose) == ui.PurposeWAN && n.WANNetworkGroup != nil {
					out = append(out, n)
				}
			}
			return out, nil
		},
		GetID: func(s *ui.Network) string { return s.ID },
		SetID: func(s *ui.Network, id string) { s.ID = id },
	}
}

// dnsAddrValue maps a controller WAN DNS address pointer to a Terraform
// value, treating a nil pointer and an empty string alike as null -- the
// controller returns "" for this unconfigured Optional field, which would
// otherwise conflict with a planned null (#333).
func dnsAddrValue(p *string) types.String {
	if p == nil || *p == "" {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// decodeWANVLAN always builds the object: the controller omits the VLAN id
// when unset, and mapping that to the schema default (0) rather than null is
// what lets an imported WAN plan clean without an apply (#262).
func decodeWANVLAN(
	ctx context.Context,
	sdk *ui.Network,
	_ types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	id := int64(0)
	if sdk.WANVLAN != nil {
		id = *sdk.WANVLAN
	}
	value := vlanModel{
		Enabled: types.BoolValue(util.OrZero(sdk.WANVLANEnabled)),
		ID:      types.Int64Value(id),
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	diags.Append(d...)
	return object, diags
}

func decodeWANEgressQOS(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.WANEgressQOSEnabled != nil || sdk.WANEgressQOS != nil
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(egressQosModel{}.AttributeTypes()), diags
	}
	var current egressQosModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.WANEgressQOSEnabled != nil {
		current.Enabled = types.BoolValue(*sdk.WANEgressQOSEnabled)
	}
	if sdk.WANEgressQOS != nil {
		current.Priority = types.Int64Value(*sdk.WANEgressQOS)
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANDNS(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.WANDNS1 != nil || sdk.WANDNS2 != nil ||
		sdk.WANIPV6DNS1 != nil || sdk.WANIPV6DNS2 != nil ||
		sdk.WANDNSPreference != nil || sdk.WANIPV6DNSPreference != nil
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(dnsModel{}.AttributeTypes()), diags
	}
	var current dnsModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.WANDNS1 != nil {
		current.Primary = dnsAddrValue(sdk.WANDNS1)
	}
	if sdk.WANDNS2 != nil {
		current.Secondary = dnsAddrValue(sdk.WANDNS2)
	}
	if sdk.WANIPV6DNS1 != nil {
		current.IPv6Primary = dnsAddrValue(sdk.WANIPV6DNS1)
	}
	if sdk.WANIPV6DNS2 != nil {
		current.IPv6Secondary = dnsAddrValue(sdk.WANIPV6DNS2)
	}
	if sdk.WANDNSPreference != nil {
		current.Preference = types.StringValue(*sdk.WANDNSPreference)
	}
	if sdk.WANIPV6DNSPreference != nil {
		current.IPv6Preference = types.StringValue(*sdk.WANIPV6DNSPreference)
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANDHCP(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.WANDHCPCos != nil || len(sdk.WANDHCPOptions) > 0
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(dhcpWanModel{}.AttributeTypes()), diags
	}
	var current dhcpWanModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.WANDHCPCos != nil {
		current.CoS = types.Int64Value(*sdk.WANDHCPCos)
	}
	optionType := types.ObjectType{AttrTypes: dhcpOptionModel{}.AttributeTypes()}
	if len(sdk.WANDHCPOptions) > 0 {
		values := make([]attr.Value, len(sdk.WANDHCPOptions))
		for i, opt := range sdk.WANDHCPOptions {
			value, d := types.ObjectValue(dhcpOptionModel{}.AttributeTypes(), map[string]attr.Value{
				"option_number": types.Int64PointerValue(opt.OptionNumber),
				"value":         types.StringPointerValue(opt.Value),
			})
			diags.Append(d...)
			values[i] = value
		}
		list, d := types.ListValue(optionType, values)
		diags.Append(d...)
		current.Options = list
	} else if current.Options.IsNull() || current.Options.IsUnknown() {
		current.Options = types.ListNull(optionType)
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANDHCPv6(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.WANDHCPv6Cos != nil || sdk.WANDHCPv6PDSize != nil ||
		sdk.IPV6WANDelegationType != nil || len(sdk.WANDHCPv6Options) > 0
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(dhcpv6WanModel{}.AttributeTypes()), diags
	}
	var current dhcpv6WanModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.WANDHCPv6Cos != nil {
		current.CoS = types.Int64Value(*sdk.WANDHCPv6Cos)
	}
	if sdk.WANDHCPv6PDSize != nil {
		current.PDSize = types.Int64Value(*sdk.WANDHCPv6PDSize)
	}
	current.PDSizeAuto = types.BoolValue(util.OrZero(sdk.WANDHCPv6PDSizeAuto))
	if sdk.IPV6WANDelegationType != nil {
		current.DelegationType = types.StringValue(*sdk.IPV6WANDelegationType)
	}
	optionType := types.ObjectType{AttrTypes: dhcpOptionModel{}.AttributeTypes()}
	if len(sdk.WANDHCPv6Options) > 0 {
		values := make([]attr.Value, len(sdk.WANDHCPv6Options))
		for i, opt := range sdk.WANDHCPv6Options {
			value, d := types.ObjectValue(dhcpOptionModel{}.AttributeTypes(), map[string]attr.Value{
				"option_number": types.Int64PointerValue(opt.OptionNumber),
				"value":         types.StringPointerValue(opt.Value),
			})
			diags.Append(d...)
			values[i] = value
		}
		list, d := types.ListValue(optionType, values)
		diags.Append(d...)
		current.Options = list
	} else if current.Options.IsNull() || current.Options.IsUnknown() {
		current.Options = types.ListNull(optionType)
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANSmartQ(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := util.OrZero(sdk.WANSmartQEnabled) || sdk.WANSmartQUpRate != nil || sdk.WANSmartQDownRate != nil
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(smartqModel{}.AttributeTypes()), diags
	}
	var current smartqModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if hasData {
		current.Enabled = types.BoolValue(util.OrZero(sdk.WANSmartQEnabled))
		if sdk.WANSmartQUpRate != nil {
			current.UpRate = types.Int64Value(*sdk.WANSmartQUpRate)
		}
		if sdk.WANSmartQDownRate != nil {
			current.DownRate = types.Int64Value(*sdk.WANSmartQDownRate)
		}
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANUPnP(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.UPnPEnabled != nil || sdk.UPnPWANInterface != nil ||
		sdk.UPnPNatPMPEnabled != nil || sdk.UPnPSecureMode != nil
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(upnpModel{}.AttributeTypes()), diags
	}
	var current upnpModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.UPnPEnabled != nil {
		current.Enabled = types.BoolValue(*sdk.UPnPEnabled)
	}
	if sdk.UPnPWANInterface != nil {
		current.WANInterface = types.StringValue(*sdk.UPnPWANInterface)
	}
	if sdk.UPnPNatPMPEnabled != nil {
		current.NatPMPEnabled = types.BoolValue(*sdk.UPnPNatPMPEnabled)
	}
	if sdk.UPnPSecureMode != nil {
		current.SecureMode = types.BoolValue(*sdk.UPnPSecureMode)
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANLoadBalance(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.WANLoadBalanceType != nil || sdk.WANLoadBalanceWeight != nil ||
		sdk.WANFailoverPriority != nil
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(loadBalanceModel{}.AttributeTypes()), diags
	}
	var current loadBalanceModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.WANLoadBalanceType != nil {
		current.Type = types.StringValue(*sdk.WANLoadBalanceType)
	}
	if sdk.WANLoadBalanceWeight != nil {
		current.Weight = types.Int64Value(*sdk.WANLoadBalanceWeight)
	}
	if sdk.WANFailoverPriority != nil {
		current.FailoverPriority = types.Int64Value(*sdk.WANFailoverPriority)
	}
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

func decodeWANIGMPProxy(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasData := sdk.IGMPProxyFor != nil || util.OrZero(sdk.IGMPProxyUpstream)
	if !wanPriorKnown(prior) && !hasData {
		return types.ObjectNull(igmpProxyModel{}.AttributeTypes()), diags
	}
	var current igmpProxyModel
	wanPriorMembers(ctx, &diags, prior, &current)
	if sdk.IGMPProxyFor != nil {
		current.Downstream = types.StringValue(*sdk.IGMPProxyFor)
	}
	current.Upstream = types.BoolValue(util.OrZero(sdk.IGMPProxyUpstream))
	object, d := types.ObjectValueFrom(ctx, current.AttributeTypes(), current)
	diags.Append(d...)
	return object, diags
}

// decodeWANProviderCapabilities only takes the controller's answer when it
// carries data; a nil or empty response preserves what state held, matching
// the hand networkToModel.
func decodeWANProviderCapabilities(
	ctx context.Context,
	sdk *ui.Network,
	prior types.Object,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	if caps := sdk.WANProviderCapabilities; caps != nil &&
		(caps.DownloadKilobitsPerSecond != nil || caps.UploadKilobitsPerSecond != nil) {
		object, d := types.ObjectValue(providerCapabilitiesModel{}.AttributeTypes(),
			map[string]attr.Value{
				"download_kilobits_per_second": types.Int64PointerValue(
					caps.DownloadKilobitsPerSecond),
				"upload_kilobits_per_second": types.Int64PointerValue(
					caps.UploadKilobitsPerSecond),
			})
		diags.Append(d...)
		return object, diags
	}
	if wanPriorKnown(prior) {
		// The same unknown-member resolution as the merge path: on create
		// this prior is the plan's object, and returning it unresolved would
		// hand Terraform an unknown after apply.
		return wanResolveUnknowns(ctx, &diags, prior), diags
	}
	return types.ObjectNull(providerCapabilitiesModel{}.AttributeTypes()), diags
}
