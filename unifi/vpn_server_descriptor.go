package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/cidrtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_vpn_server "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_server"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

type (
	vpnServerChange   = resourcekit.Change[vpnServerKitModel]
	vpnServerReceived = resourcekit.Received[vpnServerKitModel]
)

// vpnServerKind is the vpn_type of the block the model sets, empty when it
// sets none.
func vpnServerKind(m *vpnServerKitModel) string {
	set := func(block types.Object) bool { return !block.IsNull() && !block.IsUnknown() }
	switch {
	case set(m.Wireguard):
		return "wireguard-server"
	case set(m.L2TP):
		return "l2tp-server"
	case set(m.Openvpn):
		return "openvpn-server"
	}
	return ""
}

func vpnServerWriteKind(_ context.Context, c vpnServerChange, p *ui.UserVPNPatch) diag.Diagnostics {
	var diags diag.Diagnostics
	kind := vpnServerKind(c.Next)
	if kind == "" {
		diags.AddError(
			"Missing VPN Type Configuration",
			"Exactly one of `wireguard`, `l2tp`, or `openvpn` must be specified.",
		)
		return diags
	}
	p.VPNType = ui.Set(kind)
	p.SettingPreference = ui.Set("manual")
	return diags
}

// setNonEmpty sets a patch member from a value that is known and not empty.
func setNonEmpty(member *ui.Opt[string], value types.String) {
	if value.ValueString() != "" {
		*member = ui.Set(value.ValueString())
	}
}

func vpnServerWriteDNS(ctx context.Context, c vpnServerChange, p *ui.UserVPNPatch) diag.Diagnostics {
	servers, diags := vpnServerDNSServerList(ctx, c.Next.DNS)
	var before []string
	if c.Prior != nil {
		held, d := vpnServerDNSServerList(ctx, c.Prior.DNS)
		diags.Append(d...)
		before = held
	}
	enabled, ok := c.Next.DNS.Attributes()["enabled"].(types.Bool)
	switch {
	case ok && !enabled.IsNull() && !enabled.IsUnknown():
		p.DHCPDDNSEnabled = ui.Set(enabled.ValueBool())
	case len(servers) > 0:
		p.DHCPDDNSEnabled = ui.Set(true)
	}
	vpnServerDNSServersToNetwork(servers, before, p)
	return diags
}

// vpnServerDNSServerList reads dns.servers as a plain slice, empty (not an
// error) when the block or the list itself is null or unknown.
func vpnServerDNSServerList(ctx context.Context, object types.Object) ([]string, diag.Diagnostics) {
	servers, ok := object.Attributes()["servers"].(types.List)
	if !ok || servers.IsNull() || servers.IsUnknown() {
		return nil, nil
	}
	var out []string
	diags := servers.ElementsAs(ctx, &out, false)
	return out, diags
}

func vpnServerReadDNS(
	ctx context.Context, sdk *ui.Network, in vpnServerReceived, m *vpnServerKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	object, d := types.ObjectValue(vpnServerDNSModel{}.AttributeTypes(), map[string]attr.Value{
		"enabled": types.BoolValue(util.OrZero(sdk.DHCPDDNSEnabled)),
		"servers": vpnServerDNSServersFromNetwork(ctx, &diags, sdk, vpnServerDNSServersTouched(in.Known.DNS)),
	})
	diags.Append(d...)
	m.DNS = object
	return diags
}

// vpnServerDNSServersTouched reports whether a dns block names servers, an
// empty list included.
func vpnServerDNSServersTouched(object types.Object) bool {
	servers, ok := object.Attributes()["servers"].(types.List)
	return ok && !servers.IsNull() && !servers.IsUnknown()
}

func vpnServerWriteWAN(ctx context.Context, c vpnServerChange, p *ui.UserVPNPatch) diag.Diagnostics {
	if c.Next.WAN.IsNull() || c.Next.WAN.IsUnknown() {
		return nil
	}
	var wan vpnServerWANModel
	diags := c.Next.WAN.As(ctx, &wan, basetypes.ObjectAsOptions{})
	vpnServerWANIPToNetwork(vpnServerKind(c.Next), wan.IP, p)
	vpnServerWANInterfaceToNetwork(vpnServerKind(c.Next), wan.Interface, p)
	return diags
}

func vpnServerReadWAN(
	_ context.Context, sdk *ui.Network, _ vpnServerReceived, m *vpnServerKitModel,
) (diags diag.Diagnostics) {
	m.WAN, diags = types.ObjectValue(vpnServerWANModel{}.AttributeTypes(), map[string]attr.Value{
		"ip":        vpnServerWANIPFromNetwork(sdk),
		"interface": vpnServerWANInterfaceFromNetwork(sdk),
	})
	return diags
}

func vpnServerWriteWireguard(ctx context.Context, c vpnServerChange, p *ui.UserVPNPatch) diag.Diagnostics {
	if vpnServerKind(c.Next) != "wireguard-server" {
		return nil
	}
	var wg vpnServerWireguardModel
	diags := c.Next.Wireguard.As(ctx, &wg, basetypes.ObjectAsOptions{})
	key := wg.PrivateKey.ValueString()
	if key == "" && c.Prior == nil {
		generated, err := generateWireGuardPrivateKey()
		if err != nil {
			diags.AddError("Unable to generate WireGuard private key", resourcekit.DiagErrorText(err))
			return diags
		}
		key = generated
	}
	if key != "" {
		if _, err := wireguardPublicKey(key); err != nil {
			diags.AddAttributeError(path.Root("wireguard").AtName("private_key"),
				"Invalid WireGuard Private Key", resourcekit.DiagErrorText(err))
			return diags
		}
		p.WireguardPrivateKey = ui.Set(key)
	}
	vpnServerLocalPortToNetwork(wg.Port, p)
	return diags
}

// vpnServerReadWireguard derives the public key, which the controller never
// returns. It reads the private key from what is known when a view-only login
// is not shown it.
func vpnServerReadWireguard(
	_ context.Context, sdk *ui.Network, in vpnServerReceived, m *vpnServerKitModel,
) diag.Diagnostics {
	if vpnServerType(sdk) != "wireguard-server" {
		m.Wireguard = types.ObjectNull(vpnServerWireguardModel{}.AttributeTypes())
		return nil
	}
	var diags diag.Diagnostics
	key := types.StringPointerValue(sdk.WireguardPrivateKey)
	if known, ok := in.Known.Wireguard.Attributes()["private_key"].(types.String); ok && key.IsNull() && !known.IsUnknown() {
		key = known
	}
	public := types.StringPointerValue(sdk.WireguardPublicKey)
	if public.ValueString() == "" && key.ValueString() != "" {
		derived, err := wireguardPublicKey(key.ValueString())
		if err != nil {
			diags.AddError(
				"Cannot derive the WireGuard public key",
				"The controller does not return wireguard_public_key, so the provider "+
					"derives it from the private key. That failed: "+resourcekit.DiagErrorText(err),
			)
			return diags
		}
		public = types.StringValue(derived)
	}
	object, d := types.ObjectValue(vpnServerWireguardModel{}.AttributeTypes(), map[string]attr.Value{
		"private_key": key,
		"public_key":  public,
		"port":        vpnServerLocalPortFromNetwork(sdk),
	})
	diags.Append(d...)
	m.Wireguard = object
	return diags
}

func vpnServerWriteL2TP(ctx context.Context, c vpnServerChange, p *ui.UserVPNPatch) diag.Diagnostics {
	if vpnServerKind(c.Next) != "l2tp-server" {
		return nil
	}
	var l2tp vpnServerL2TPModel
	diags := c.Next.L2TP.As(ctx, &l2tp, basetypes.ObjectAsOptions{})
	p.L2TpAllowWeakCiphers = ui.Set(l2tp.AllowWeakCiphers.ValueBool())
	setNonEmpty(&p.IPSecPreSharedKey, l2tp.PreSharedKey)
	return diags
}

func vpnServerReadL2TP(
	_ context.Context, sdk *ui.Network, _ vpnServerReceived, m *vpnServerKitModel,
) (diags diag.Diagnostics) {
	if vpnServerType(sdk) != "l2tp-server" {
		m.L2TP = types.ObjectNull(vpnServerL2TPModel{}.AttributeTypes())
		return nil
	}
	m.L2TP, diags = types.ObjectValue(vpnServerL2TPModel{}.AttributeTypes(), map[string]attr.Value{
		"allow_weak_ciphers": types.BoolValue(util.OrZero(sdk.L2TpAllowWeakCiphers)),
		"pre_shared_key":     types.StringPointerValue(sdk.IPSecPreSharedKey),
	})
	return diags
}

// vpnServerWriteOpenVPN sends back the certificates and keys state holds. On
// create they are unknown, and the controller issues them.
func vpnServerWriteOpenVPN(ctx context.Context, c vpnServerChange, p *ui.UserVPNPatch) diag.Diagnostics {
	if vpnServerKind(c.Next) != "openvpn-server" {
		return nil
	}
	var ovpn vpnServerOpenVPNModel
	diags := c.Next.Openvpn.As(ctx, &ovpn, basetypes.ObjectAsOptions{})
	vpnServerLocalPortToNetwork(ovpn.Port, p)
	setNonEmpty(&p.OpenVPNMode, ovpn.Mode)
	setNonEmpty(&p.OpenVPNEncryptionCipher, ovpn.EncryptionCipher)
	setNonEmpty(&p.ServerCrt, ovpn.ServerCrt)
	setNonEmpty(&p.ServerKey, ovpn.ServerKey)
	setNonEmpty(&p.DhKey, ovpn.DhKey)
	setNonEmpty(&p.SharedClientKey, ovpn.SharedClientKey)
	setNonEmpty(&p.SharedClientCrt, ovpn.SharedClientCrt)
	setNonEmpty(&p.AuthKey, ovpn.AuthKey)
	setNonEmpty(&p.CaCrt, ovpn.CaCrt)
	setNonEmpty(&p.CaKey, ovpn.CaKey)
	return diags
}

func vpnServerReadOpenVPN(
	_ context.Context, sdk *ui.Network, _ vpnServerReceived, m *vpnServerKitModel,
) (diags diag.Diagnostics) {
	if vpnServerType(sdk) != "openvpn-server" {
		m.Openvpn = types.ObjectNull(vpnServerOpenVPNModel{}.AttributeTypes())
		return nil
	}
	m.Openvpn, diags = types.ObjectValue(vpnServerOpenVPNModel{}.AttributeTypes(), map[string]attr.Value{
		"port":              vpnServerLocalPortFromNetwork(sdk),
		"mode":              types.StringPointerValue(sdk.OpenVPNMode),
		"encryption_cipher": types.StringPointerValue(sdk.OpenVPNEncryptionCipher),
		"server_crt":        types.StringPointerValue(sdk.ServerCrt),
		"server_key":        types.StringPointerValue(sdk.ServerKey),
		"dh_key":            types.StringPointerValue(sdk.DhKey),
		"shared_client_key": types.StringPointerValue(sdk.SharedClientKey),
		"shared_client_crt": types.StringPointerValue(sdk.SharedClientCrt),
		"auth_key":          types.StringPointerValue(sdk.AuthKey),
		"ca_crt":            types.StringPointerValue(sdk.CaCrt),
		"ca_key":            types.StringPointerValue(sdk.CaKey),
	})
	return diags
}

func vpnServerKitSpec() resourcekit.Spec[vpnServerKitModel, ui.Network] {
	return resourcekit.Spec[vpnServerKitModel, ui.Network]{
		Patch:    vpnServerPatchBackend(nil),
		TypeName: "vpn_server",
		Subject:  "VPN Server",
		ID:       func(m *vpnServerKitModel) *types.String { return &m.ID },
		Site:     func(m *vpnServerKitModel) *types.String { return &m.Site },
		Timeouts: func(m *vpnServerKitModel) *timeouts.Value { return &m.Timeouts },
		// Derived by vpnServerReadWireguard; the patch has no such member.
		MappedElsewhere: []string{"wireguard_public_key"},
		ClearedWhenEmpty: []string{
			"wireguard.private_key", "l2tp.pre_shared_key",
			"openvpn.auth_key", "openvpn.ca_crt", "openvpn.ca_key", "openvpn.dh_key",
			"openvpn.server_crt", "openvpn.server_key",
			"openvpn.shared_client_crt", "openvpn.shared_client_key",
		},
		Fields: resourcekit.Override(vpnServerGenFields(), []resourcekit.Field[vpnServerKitModel, ui.Network]{
			resourcekit.Patched(resourcekit.StringLikePtrField[vpnServerKitModel, ui.Network, cidrtypes.IPv4Prefix]{
				Wire:  "ip_subnet",
				Model: func(m *vpnServerKitModel) *cidrtypes.IPv4Prefix { return &m.Subnet },
				SDK:   func(s *ui.Network) **string { return &s.IPSubnet },
				New: func(v basetypes.StringValue) cidrtypes.IPv4Prefix {
					return cidrtypes.IPv4Prefix{StringValue: v}
				},
			}, func(p *ui.UserVPNPatch) *ui.Opt[string] { return &p.IPSubnet }),
			resourcekit.CustomField[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
				Wires: []string{"vpn_type", "setting_preference"},
				Write: vpnServerWriteKind,
			},
			resourcekit.CustomField[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
				Wires: []string{
					"dhcpd_dns_enabled", "dhcpd_dns_1", "dhcpd_dns_2", "dhcpd_dns_3", "dhcpd_dns_4",
				},
				Write: vpnServerWriteDNS,
				Read:  vpnServerReadDNS,
			},
			resourcekit.CustomField[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
				Wires: []string{
					"wireguard_local_wan_ip", "wireguard_interface",
					"l2tp_local_wan_ip", "l2tp_interface",
					"openvpn_local_wan_ip", "openvpn_interface",
				},
				Write: vpnServerWriteWAN,
				Read:  vpnServerReadWAN,
			},
			resourcekit.CustomField[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
				Wires: []string{"x_wireguard_private_key", "local_port"},
				Write: vpnServerWriteWireguard,
				Read:  vpnServerReadWireguard,
			},
			resourcekit.CustomField[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
				Wires: []string{"l2tp_allow_weak_ciphers", "x_ipsec_pre_shared_key"},
				Write: vpnServerWriteL2TP,
				Read:  vpnServerReadL2TP,
			},
			resourcekit.CustomField[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
				Wires: []string{
					"local_port", "openvpn_mode", "openvpn_encryption_cipher",
					"x_server_crt", "x_server_key", "x_dh_key",
					"x_shared_client_key", "x_shared_client_crt",
					"x_auth_key", "x_ca_crt", "x_ca_key",
				},
				Write: vpnServerWriteOpenVPN,
				Read:  vpnServerReadOpenVPN,
			},
		}),
		// Seeded here as well as in vpnServerKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Network]{
			GetID: func(s *ui.Network) string { return s.ID },
			SetID: func(s *ui.Network, id string) { s.ID = id },
		},
	}
}

func vpnServerKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_vpn_server.VpnServerResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         2,
		IdentityVersion: 3,
		Rewrite:         communityVPNServer,
	}
}

func vpnServerKitList() resourcekit.ListSpec[ui.Network] {
	return resourcekit.ListSpec[ui.Network]{
		ConfigSchema: resourcekit.ListSchema("VPN servers", []string{"name"}),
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

func vpnServerKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return client.GetNetwork(ctx, site, id)
		},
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

func vpnServerPatchBackend(client *ui.ApiClient) resourcekit.Patcher[vpnServerKitModel, ui.Network] {
	return resourcekit.PatchBackend[vpnServerKitModel, ui.Network, ui.UserVPNPatch]{
		Create: resourcekit.CreateFrom[vpnServerKitModel, ui.Network, ui.UserVPNPatch](
			func(ctx context.Context, site string, in *ui.Network) (*ui.Network, error) {
				in.Purpose = new(ui.PurposeUserVPN)
				return client.CreateNetwork(ctx, site, in)
			}),
		Patch: client.PatchNetworkUserVPN,
	}
}
