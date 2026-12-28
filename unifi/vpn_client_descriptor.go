package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/cidrtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
	resource_vpn_client "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_client"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// vpnClientAfterReceive carries forward what the controller cannot report.
//
// prior is the plan on create, the state on read, and the state with the
// plan applied on update.
func vpnClientAfterReceive(
	ctx context.Context,
	_ *ui.Network,
	model *vpnClientKitModel,
	prior vpnClientKitModel,
	_ any,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if prior.Wireguard.IsNull() || prior.Wireguard.IsUnknown() {
		return diags
	}
	var before wireguardModel
	diags.Append(prior.Wireguard.As(ctx, &before, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return diags
	}
	if before.Configuration.IsNull() || before.Configuration.IsUnknown() {
		return diags
	}
	if model.Wireguard.IsNull() || model.Wireguard.IsUnknown() {
		return diags
	}
	var after wireguardModel
	diags.Append(model.Wireguard.As(ctx, &after, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return diags
	}

	// configuration and peer are mutually exclusive; the schema accepts only one.
	after.Configuration = before.Configuration
	after.Peer = types.ObjectNull(wireguardPeerModel{}.AttributeTypes())
	// The controller reports DNS servers back in the file's order, not the
	// block's, so prior is what matches what the practitioner wrote.
	after.DnsServers = before.DnsServers
	// File mode only: the controller's stored key parsed from a file need not
	// match the file's own bytes, so prior is authoritative here.
	after.PrivateKey = before.PrivateKey
	after.PresharedKey = before.PresharedKey
	after.PresharedKeyEnabled = before.PresharedKeyEnabled

	object, d := types.ObjectValueFrom(ctx, after.AttributeTypes(), after)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.Wireguard = object
	return diags
}

// vpnClientBeforeSend sets the WireGuard private key from the write-only
// wireguard.private_key_wo, reading it from config since Terraform nulls
// write-only attributes in every persisted plan, then clears any DNS server
// prior held that this apply's effective list no longer reaches (see
// vpnClientClearDroppedDNS).
func vpnClientBeforeSend(
	ctx context.Context,
	config, effective *vpnClientKitModel,
	prior vpnClientKitModel,
	sdk *ui.Network,
	_ any,
) diag.Diagnostics {
	var diags diag.Diagnostics
	if !config.Wireguard.IsNull() && !config.Wireguard.IsUnknown() {
		var wireguard wireguardModel
		diags.Append(config.Wireguard.As(ctx, &wireguard, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return diags
		}
		if wo := wireguard.PrivateKeyWO; !wo.IsNull() && !wo.IsUnknown() && wo.ValueString() != "" {
			sdk.WireguardPrivateKey = wo.ValueStringPointer()
		}
	}
	diags.Append(vpnClientClearDroppedDNS(ctx, &prior, effective, sdk)...)
	return diags
}

// vpnClientUnwritableWires drops a DNS slot from the mask when neither
// Encode nor vpnClientClearDroppedDNS wrote it -- the shared "servers part
// of this apply at all" predicate in vpnClientKitSpec puts both dhcpd_dns_1
// and dhcpd_dns_2 in the mask together, but a one-server apply only ever
// fills the first, and go-unifi's masked write turns a nil pointer named in
// the mask into a JSON null, not "leave alone". Unlike a plain zero check,
// "" is NOT unwritable here: it is vpnClientClearDroppedDNS's own,
// deliberate clear, and must stay on the mask for the write to say
// anything.
func vpnClientUnwritableWires(sdk *ui.Network) []string {
	var unwritable []string
	for name, value := range map[string]*string{
		"dhcpd_dns_1": sdk.DHCPDDNS1,
		"dhcpd_dns_2": sdk.DHCPDDNS2,
	} {
		if value == nil {
			unwritable = append(unwritable, name)
		}
	}
	return unwritable
}

func vpnClientKitSpec() resourcekit.Spec[vpnClientKitModel, ui.Network] {
	return resourcekit.Spec[vpnClientKitModel, ui.Network]{
		TypeName: "vpn_client",
		Subject:  "VPN Client",
		New: func() *ui.Network {
			network := &ui.Network{}
			vpnClientBranch(network)
			return network
		},
		ID:       func(m *vpnClientKitModel) *types.String { return &m.ID },
		Site:     func(m *vpnClientKitModel) *types.String { return &m.Site },
		Timeouts: func(m *vpnClientKitModel) *timeouts.Value { return &m.Timeouts },
		// AlwaysWire is required: no attribute carries purpose/vpn_type, so
		// without it an update omits them and the controller picks the wrong encoder.
		AlwaysWire:       vpnClientBranchWires,
		BeforeSend:       vpnClientBeforeSend,
		AfterReceive:     vpnClientAfterReceive,
		ClearedWhenEmpty: []string{"wireguard.private_key", "wireguard.preshared_key"},
		UnwritableWires:  vpnClientUnwritableWires,
		Fields: resourcekit.Override(vpnClientGenFields(), []resourcekit.Field[vpnClientKitModel, ui.Network]{
			resourcekit.StringLikePtrField[vpnClientKitModel, ui.Network, cidrtypes.IPv4Prefix]{
				Wire:  "ip_subnet",
				Model: func(m *vpnClientKitModel) *cidrtypes.IPv4Prefix { return &m.Subnet },
				SDK:   func(s *ui.Network) **string { return &s.IPSubnet },
				New: func(v basetypes.StringValue) cidrtypes.IPv4Prefix {
					return cidrtypes.IPv4Prefix{StringValue: v}
				},
			},
			// Declared inline, not via a helper: the mapping reader parses a Fields
			// entry as a composite literal, so indirection would hide these wire
			// names and their attributes would silently stop applying.
			resourcekit.ScatteredObjectField[vpnClientKitModel, ui.Network]{
				Wires: []string{
					"x_wireguard_private_key",
					"wireguard_interface",
					"wireguard_client_preshared_key_enabled",
					"wireguard_client_preshared_key",
					"wireguard_client_mode",
					"wireguard_client_peer_public_key",
					"wireguard_client_peer_ip",
					"wireguard_client_peer_port",
					"dhcpd_dns_1",
					"dhcpd_dns_2",
				},
				Model:     func(m *vpnClientKitModel) *types.Object { return &m.Wireguard },
				AttrTypes: wireguardModel{}.AttributeTypes(),
				// dhcpd_dns_1 and dhcpd_dns_2 share nth=1's predicate --
				// "does something supply at least one DNS server" -- rather
				// than dhcpd_dns_2 keying on nth=2: a one-server apply would
				// then exclude dhcpd_dns_2 from the mask, and
				// vpnClientClearDroppedDNS needs it IN the mask to clear a
				// second server prior held. vpnClientUnwritableWires narrows
				// the mask back down once Encode and vpnClientClearDroppedDNS
				// have both decided which of the two this apply writes.
				ConditionalWires: map[string]func(types.Object) bool{
					"dhcpd_dns_1":                      vpnClientWireguardWritesDNS(1),
					"dhcpd_dns_2":                      vpnClientWireguardWritesDNS(1),
					"wireguard_client_mode":            vpnClientWireguardWritesPeer,
					"wireguard_client_peer_public_key": vpnClientWireguardWritesPeer,
					"wireguard_client_peer_ip":         vpnClientWireguardWritesPeer,
					"wireguard_client_peer_port":       vpnClientWireguardWritesPeer,
					"wireguard_client_preshared_key":   vpnClientWireguardWritesPresharedKey,
				},
				Encode: encodeVPNClientWireguard,
				Decode: decodeVPNClientWireguard,
			},
		}),
	}
}

func vpnClientKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_vpn_client.VpnClientResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func vpnClientKitList() resourcekit.ListSpec[ui.Network] {
	return resourcekit.ListSpec[ui.Network]{
		ConfigSchema: resourcekit.ListSchema("VPN clients", []string{"name"}),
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

func vpnClientKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Create: func(ctx context.Context, site string, in *ui.Network) (*ui.Network, error) {
			return client.CreateNetwork(ctx, site, in)
		},
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return client.GetNetwork(ctx, site, id)
		},
		UpdateFields: func(ctx context.Context, site string, in *ui.Network, fields ...string) (*ui.Network, error) {
			return client.UpdateNetworkFields(ctx, site, in, fields...)
		},
		// The controller's delete call requires the network's name, which
		// Backend.Delete's site/id signature doesn't carry, so this reads it first.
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
		List: func(ctx context.Context, site string) ([]ui.Network, error) {
			return client.ListNetwork(ctx, site)
		},
		GetID: func(s *ui.Network) string { return s.ID },
		SetID: func(s *ui.Network, id string) { s.ID = id },
	}
}
