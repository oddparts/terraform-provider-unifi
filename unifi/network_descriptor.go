package unifi

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/cidrtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

type netModel = networkKitModel

// strPtrOrNull is stringOrNull for a pointer: nil and "" are both absence.
func strPtrOrNull(ptr *string) types.String {
	if ptr == nil || *ptr == "" {
		return types.StringNull()
	}
	return types.StringValue(*ptr)
}

func networkKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return client.GetNetwork(ctx, site, id)
		},
		ReadByName: func(ctx context.Context, site, name string) (*ui.Network, error) {
			return client.GetNetworkByName(ctx, site, name)
		},
		// Delete needs the name but Backend.Delete only gets a site and id; one
		// read answers it, and the object is about to be destroyed anyway.
		Delete: func(ctx context.Context, site, id string) error {
			existing, err := client.GetNetwork(ctx, site, id)
			if err != nil {
				return err
			}
			name := ""
			if existing.Name != nil {
				name = *existing.Name
			}
			return client.DeleteNetwork(ctx, site, id, name)
		},
		List:  networksOf(client, ui.PurposeCorporate, ui.PurposeGuest, ui.PurposeVLANOnly),
		GetID: func(s *ui.Network) string { return s.ID },
	}
}

// networksOf lists the networks of the given purposes. LANs, WANs and VPNs
// share one collection on the controller.
func networksOf(client *ui.ApiClient, purposes ...string) func(context.Context, string) ([]ui.Network, error) {
	return func(ctx context.Context, site string) ([]ui.Network, error) {
		all, err := client.ListNetwork(ctx, site)
		return slices.DeleteFunc(all, func(n ui.Network) bool {
			return !slices.Contains(purposes, util.OrZero(n.Purpose))
		}), err
	}
}

func networkPatchBackend(client *ui.ApiClient) resourcekit.Patcher[netModel, ui.Network] {
	write := keepingV1(client, "networkconf", client.PatchNetworkLAN, client.GetNetwork, keepRules{
		"nat_outbound_ip_addresses": {by: "wan_network_group"},
	})
	return resourcekit.PatchBackend[netModel, ui.Network, ui.LANPatch]{
		Create: resourcekit.CreateFrom[netModel, ui.Network, ui.LANPatch](
			func(ctx context.Context, site string, in *ui.Network) (*ui.Network, error) {
				networkCreateDefaults(in)
				return client.CreateNetwork(ctx, site, in)
			}),
		Patch: write,
		Trim: func(c networkChange, p *ui.LANPatch) {
			if purpose, _ := p.Purpose.Get(); c.Prior != nil && purpose == ui.PurposeVLANOnly {
				*p = *networkVLANOnlyPatch(p)
			}
		},
		Together: [][]string{
			{"vlan", "vlan_enabled"},
			{"dhcpguard_enabled", "dhcpd_ip_1", "dhcpd_ip_2", "dhcpd_ip_3"},
			{"dhcpd_dns_1", "dhcpd_dns_2", "dhcpd_dns_3", "dhcpd_dns_4"},
			{"dhcpd_ntp_1", "dhcpd_ntp_2"},
			{"dhcpd_wins_1", "dhcpd_wins_2"},
			{"dhcpdv6_dns_1", "dhcpdv6_dns_2", "dhcpdv6_dns_3", "dhcpdv6_dns_4"},
		},
		Complete: func(ctx context.Context, site, id string, _ networkChange, p *ui.LANPatch) error {
			return networkKeepGuarding(ctx, client, site, id, p)
		},
	}
}

// networkKeepGuarding repeats the stored second and third DHCP server of a
// guarded network: the controller clears both when an update leaves them out.
func networkKeepGuarding(ctx context.Context, client *ui.ApiClient, site, id string, p *ui.LANPatch) error {
	if !p.DHCPguardEnabled.IsZero() {
		return nil
	}
	stored, err := client.GetNetwork(ctx, site, id)
	if err != nil {
		return err
	}
	if util.OrZero(stored.DHCPguardEnabled) {
		setText(&p.DHCPDIP2, types.StringPointerValue(stored.DHCPDIP2))
		setText(&p.DHCPDIP3, types.StringPointerValue(stored.DHCPDIP3))
	}
	return nil
}

// networkVLANOnlyPatch keeps what a VLAN-only network stores. The SDK's own
// patch for one has no purpose, so it cannot turn another network into one.
func networkVLANOnlyPatch(p *ui.LANPatch) *ui.LANPatch {
	kept := &ui.LANPatch{Purpose: p.Purpose}
	carried := reflect.TypeFor[ui.VLANPatch]()
	from, to := reflect.ValueOf(p).Elem(), reflect.ValueOf(kept).Elem()
	for i := range carried.NumField() {
		name := carried.Field(i).Name
		to.FieldByName(name).Set(from.FieldByName(name))
	}
	return kept
}

// networkCreateDefaults gives a new network without a dhcp_server block a DHCP
// server, unless it has a relay: the controller refuses both together.
func networkCreateDefaults(in *ui.Network) {
	if in.IPAliases == nil {
		in.IPAliases = []string{}
	}
	if in.DHCPDEnabled != nil || util.OrZero(in.DHCPRelayEnabled) {
		return
	}
	in.DHCPDEnabled = new(true)
	in.DHCPDConflictChecking = new(true)
	in.DHCPDLeaseTime = new(int64(86400))
	for _, slot := range []**string{
		&in.DHCPDWins1, &in.DHCPDWins2, &in.DHCPDDNS1, &in.DHCPDDNS2, &in.DHCPDDNS3, &in.DHCPDDNS4,
	} {
		*slot = new("")
	}
}

func networkPreserveVLANOnly(model *netModel, prior netModel, sdk *ui.Network) {
	if !prior.Subnet.IsUnknown() {
		model.Subnet = prior.Subnet
	}
	if !prior.AutoScale.IsUnknown() {
		model.AutoScale = prior.AutoScale
	}
	if !prior.InternetAccess.IsUnknown() {
		model.InternetAccess = prior.InternetAccess
	}
	if !prior.GatewayType.IsUnknown() {
		model.GatewayType = prior.GatewayType
	}
	if !prior.IPv6InterfaceType.IsUnknown() {
		model.IPv6InterfaceType = prior.IPv6InterfaceType
	}
	if !prior.IPv6StaticSubnet.IsUnknown() {
		model.IPv6StaticSubnet = prior.IPv6StaticSubnet
	}
	if !prior.IPv6PDInterface.IsUnknown() {
		model.IPv6PDInterface = prior.IPv6PDInterface
	}
	if !prior.IPv6PDPrefixid.IsUnknown() {
		model.IPv6PDPrefixid = prior.IPv6PDPrefixid
	}
	if !prior.LteLAN.IsUnknown() {
		model.LteLAN = prior.LteLAN
	}
	if !prior.SettingPreference.IsUnknown() {
		model.SettingPreference = prior.SettingPreference
	} else {
		model.SettingPreference = types.StringPointerValue(sdk.SettingPreference)
	}
	if !prior.IPv6ClientAddressAssignment.IsUnknown() {
		model.IPv6ClientAddressAssignment = prior.IPv6ClientAddressAssignment
	} else {
		model.IPv6ClientAddressAssignment = types.StringPointerValue(
			sdk.IPV6ClientAddressAssignment,
		)
	}
	if !prior.IPv6RA.IsUnknown() {
		model.IPv6RA = prior.IPv6RA
	} else {
		model.IPv6RA = types.BoolValue(util.OrZero(sdk.IPV6RaEnabled))
	}
	if !prior.IPv6RAPriority.IsUnknown() {
		model.IPv6RAPriority = prior.IPv6RAPriority
	} else {
		model.IPv6RAPriority = types.StringPointerValue(sdk.IPV6RaPriority)
	}
	if !prior.IPv6RAPreferredLifetime.IsUnknown() {
		model.IPv6RAPreferredLifetime = prior.IPv6RAPreferredLifetime
	} else {
		model.IPv6RAPreferredLifetime = util.DurationPtrValue(
			sdk.IPV6RaPreferredLifetime, time.Second,
		)
	}
	if !prior.IPv6RAValidLifetime.IsUnknown() {
		model.IPv6RAValidLifetime = prior.IPv6RAValidLifetime
	} else {
		model.IPv6RAValidLifetime = util.DurationPtrValue(sdk.IPV6RaValidLifetime, time.Second)
	}
	if !prior.IPv6PDStart.IsUnknown() {
		model.IPv6PDStart = prior.IPv6PDStart
	} else {
		model.IPv6PDStart = types.StringPointerValue(sdk.IPV6PDStart)
	}
	if !prior.IPv6PDStop.IsUnknown() {
		model.IPv6PDStop = prior.IPv6PDStop
	} else {
		model.IPv6PDStop = types.StringPointerValue(sdk.IPV6PDStop)
	}
	if !prior.IPv6PDAutoPrefixidEnabled.IsUnknown() {
		model.IPv6PDAutoPrefixidEnabled = prior.IPv6PDAutoPrefixidEnabled
	} else {
		model.IPv6PDAutoPrefixidEnabled = types.BoolValue(util.OrZero(sdk.IPV6PDAutoPrefixidEnabled))
	}
	if !prior.DomainName.IsUnknown() {
		model.DomainName = prior.DomainName
	} else {
		model.DomainName = types.StringNull()
	}
}

func networkKitSpec() resourcekit.Spec[netModel, ui.Network] {
	return resourcekit.Spec[netModel, ui.Network]{
		TypeName: "network",
		Subject:  "Network",
		New:      func() *ui.Network { return &ui.Network{} },
		ID:       func(m *netModel) *types.String { return &m.ID },
		Site:     func(m *netModel) *types.String { return &m.Site },
		Timeouts: func(m *netModel) *timeouts.Value { return &m.Timeouts },
		// The documented import handle is "name=Test VLAN"; see Spec.Name.
		Name: func(m *netModel) *types.String { return &m.Name },
		// Fields is one literal because an instrument parses this file rather
		// than running it; a list built via helper calls would be invisible to
		// it, and every field in it would read as missing.
		Fields: resourcekit.Override(networkGenFields(), []resourcekit.Field[networkKitModel, ui.Network]{
			resourcekit.Patched(resourcekit.StringLikePtrField[netModel, ui.Network, cidrtypes.IPv4Prefix]{
				Wire:  "ip_subnet",
				Model: func(m *netModel) *cidrtypes.IPv4Prefix { return &m.Subnet },
				SDK:   func(s *ui.Network) **string { return &s.IPSubnet },
				New: func(v basetypes.StringValue) cidrtypes.IPv4Prefix {
					return cidrtypes.IPv4Prefix{StringValue: v}
				},
			}, func(p *ui.LANPatch) *ui.Opt[string] { return &p.IPSubnet }),
			resourcekit.Patched(resourcekit.BoolField[netModel, ui.Network]{
				Wire:        "internet_access_enabled",
				Model:       func(m *netModel) *types.Bool { return &m.InternetAccess },
				SDK:         func(s *ui.Network) **bool { return &s.InternetAccessEnabled },
				ReadDefault: true,
			}, func(p *ui.LANPatch) *ui.Opt[bool] { return &p.InternetAccessEnabled }),
			// Unlike the other strings, an empty prefix ID is a value: it asks for
			// the first prefix of the delegation.
			resourcekit.Patched(resourcekit.StringField[netModel, ui.Network]{
				Wire:  "ipv6_pd_prefixid",
				Model: func(m *netModel) *types.String { return &m.IPv6PDPrefixid },
				SDK:   func(s *ui.Network) **string { return &s.IPV6PDPrefixid },
				Elide: resourcekit.KeepZero,
			}, func(p *ui.LANPatch) *ui.Opt[string] { return &p.IPV6PDPrefixid }),
			resourcekit.Patched(resourcekit.DurationPtrField[netModel, ui.Network]{
				Wire:  "ipv6_ra_preferred_lifetime",
				Model: func(m *netModel) *timetypes.GoDuration { return &m.IPv6RAPreferredLifetime },
				SDK:   func(s *ui.Network) **int64 { return &s.IPV6RaPreferredLifetime },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			}, func(p *ui.LANPatch) *ui.Opt[int64] { return &p.IPV6RaPreferredLifetime }),
			resourcekit.Patched(resourcekit.DurationPtrField[netModel, ui.Network]{
				Wire:  "ipv6_ra_valid_lifetime",
				Model: func(m *netModel) *timetypes.GoDuration { return &m.IPv6RAValidLifetime },
				SDK:   func(s *ui.Network) **int64 { return &s.IPV6RaValidLifetime },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			}, func(p *ui.LANPatch) *ui.Opt[int64] { return &p.IPV6RaValidLifetime }),
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{"mdns_enabled"},
				Write: networkWriteMulticastDNS,
				Read:  networkReadMulticastDNS,
			},
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{"vlan", "vlan_enabled"},
				Write: networkWriteVLAN,
				Read:  networkReadVLAN,
			},
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{
					"dhcpguard_enabled", "dhcpd_ip_1", "dhcpd_ip_2", "dhcpd_ip_3",
				},
				Write: networkWriteGuarding,
				Read:  networkReadGuarding,
			},
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{
					"dhcpd_enabled", "dhcpd_start", "dhcpd_stop", "dhcpd_gateway_enabled",
					"dhcpd_conflict_checking", "dhcpd_ntp_enabled", "dhcpd_time_offset_enabled",
					"dhcpd_dns_enabled", "dhcpd_leasetime", "dhcpd_wpad_url", "dhcpd_tftp_server",
					"dhcpd_unifi_controller", "dhcpd_dns_1", "dhcpd_dns_2", "dhcpd_dns_3",
					"dhcpd_dns_4", "dhcpd_boot_enabled", "dhcpd_boot_server", "dhcpd_boot_filename",
					"dhcpd_wins_enabled", "dhcpd_wins_1", "dhcpd_wins_2",
					"dhcpd_ntp_1", "dhcpd_ntp_2",
				},
				Write: networkWriteDHCPServer,
				Read:  networkReadDHCPServer,
			},
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{
					"dhcpdv6_enabled", "dhcpdv6_dns_auto", "dhcpdv6_start", "dhcpdv6_stop",
					"dhcpdv6_leasetime", "dhcpdv6_dns_1", "dhcpdv6_dns_2", "dhcpdv6_dns_3",
					"dhcpdv6_dns_4",
				},
				Write: networkWriteDHCPV6Server,
				Read:  networkReadDHCPV6Server,
			},
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{"dhcp_relay_enabled", "dhcp_relay_servers"},
				Write: networkWriteRelay,
				Read:  networkReadRelay,
			},
			resourcekit.PatchedSlice(resourcekit.ObjectListField[netModel, ui.Network, ui.NetworkNATOutboundIPAddresses]{
				Wire:      "nat_outbound_ip_addresses",
				Model:     func(m *netModel) *types.List { return &m.NATOutboundIPAddresses },
				SDK:       func(s *ui.Network) *[]ui.NetworkNATOutboundIPAddresses { return &s.NATOutboundIPAddresses },
				AttrTypes: natOutboundIPAddresses(),
				Encode: func(
					ctx context.Context, object types.Object,
				) (ui.NetworkNATOutboundIPAddresses, diag.Diagnostics) {
					var entry natOutboundIPAddressesModel
					diags := object.As(ctx, &entry, basetypes.ObjectAsOptions{})
					if diags.HasError() {
						return ui.NetworkNATOutboundIPAddresses{}, diags
					}
					var pool []string
					if !entry.IPAddressPool.IsNull() {
						diags.Append(entry.IPAddressPool.ElementsAs(ctx, &pool, false)...)
					}
					return ui.NetworkNATOutboundIPAddresses{
						IPAddress:       new(entry.IPAddress.ValueString()),
						IPAddressPool:   pool,
						Mode:            entry.Mode.ValueStringPointer(),
						WANNetworkGroup: entry.WANNetworkGroup.ValueStringPointer(),
					}, diags
				},
				Decode: func(
					ctx context.Context, entry ui.NetworkNATOutboundIPAddresses,
				) (types.Object, diag.Diagnostics) {
					var diags diag.Diagnostics
					pool := types.ListNull(types.StringType)
					if entry.IPAddressPool != nil {
						value, d := types.ListValueFrom(ctx, types.StringType, entry.IPAddressPool)
						diags.Append(d...)
						pool = value
					}
					object, d := types.ObjectValue(natOutboundIPAddresses(), map[string]attr.Value{
						"ip_address":        util.StringValueOrNull(entry.IPAddress),
						"ip_address_pool":   pool,
						"mode":              types.StringPointerValue(entry.Mode),
						"wan_network_group": types.StringPointerValue(entry.WANNetworkGroup),
					})
					diags.Append(d...)
					return object, diags
				},
				Elide: resourcekit.KeepZero,
			}, func(p *ui.LANPatch) *ui.OptSlice[ui.NetworkNATOutboundIPAddresses] { return &p.NATOutboundIPAddresses }),
			// Last, because what a VLAN-only network leaves out is put back over
			// what the other fields read.
			resourcekit.CustomField[netModel, ui.Network, ui.LANPatch]{
				Wires: []string{"purpose", "networkgroup"},
				Write: networkWritePurpose,
				Read:  networkReadPurpose,
			},
		}),

		Patch: networkPatchBackend(nil),
		Backend: resourcekit.Backend[ui.Network]{
			// Seeded so ToModel doesn't nil-dereference: Configure replaces the
			// whole Backend, so a test binary that never calls it would panic
			// here otherwise.
			GetID: func(s *ui.Network) string { return s.ID },
		},
	}
}
