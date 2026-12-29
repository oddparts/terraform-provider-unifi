package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_device"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_firewall_group"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_vpn_server"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_wan"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_wlan"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	uitypes "oddparts.dev/go-unifi/unifi/types"
)

type deviceDataSource struct {
	lookupDataSource[deviceKitModel, ui.Device]
}

func (d *deviceDataSource) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_device"
}

func NewDeviceDataSource() datasource.DataSource {
	return &deviceDataSource{lookupDataSource[deviceKitModel, ui.Device]{
		subject: "Device",
		schema:  datasource_device.DeviceDsDataSourceSchema,
		kit: func() (resource.ResourceWithConfigure, *resourcekit.Resource[deviceKitModel, ui.Device]) {
			r := newDeviceKitResource()
			return r, &r.Resource
		},
		keys: []lookupKey[ui.Device]{
			{
				name:      "mac",
				value:     func(s *ui.Device) string { return util.OrZero(s.MAC) },
				normalize: uitypes.NormalizeMAC,
			},
			{name: "name", value: func(s *ui.Device) string { return util.OrZero(s.Name) }},
		},
		values: func(_ context.Context, m *deviceKitModel, s *ui.Device) (map[string]attr.Value, diag.Diagnostics) {
			return map[string]attr.Value{
				"mac":             m.MAC,
				"name":            m.Name,
				"model":           m.Model,
				"type":            m.Type,
				"adopted":         m.Adopted,
				"disabled":        m.Disabled,
				"state":           m.State,
				"ip":              types.StringPointerValue(s.IP),
				"mgmt_network_id": m.MgmtNetworkID,
			}, nil
		},
	}}
}

type wlanDataSource struct {
	lookupDataSource[wlanKitModel, ui.WLAN]
}

func (d *wlanDataSource) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_wlan"
}

func NewWLANDataSource() datasource.DataSource {
	return &wlanDataSource{lookupDataSource[wlanKitModel, ui.WLAN]{
		subject: "WLAN",
		schema:  datasource_wlan.WlanDsDataSourceSchema,
		kit: func() (resource.ResourceWithConfigure, *resourcekit.Resource[wlanKitModel, ui.WLAN]) {
			r := newWLANKitResource()
			return r, &r.Resource
		},
		keys: []lookupKey[ui.WLAN]{
			{name: "name", value: func(s *ui.WLAN) string { return util.OrZero(s.Name) }},
		},
		values: func(_ context.Context, m *wlanKitModel, _ *ui.WLAN) (map[string]attr.Value, diag.Diagnostics) {
			return map[string]attr.Value{
				"name":              m.Name,
				"enabled":           m.Enabled,
				"security":          m.Security,
				"wpa_mode":          m.WPAMode,
				"wpa_enc":           m.WPAEnc,
				"wpa3_support":      m.WPA3Support,
				"wpa3_transition":   m.WPA3Transition,
				"pmf_mode":          m.PMFMode,
				"wlan_band":         m.WLANBand,
				"wlan_bands":        m.WLANBands,
				"network_id":        m.NetworkID,
				"ap_group_mode":     m.APGroupMode,
				"ap_group_ids":      m.APGroupIDs,
				"user_group_id":     m.UserGroupID,
				"radius_profile_id": m.RADIUSProfileID,
				"hide_ssid":         m.HideSSID,
				"is_guest":          m.IsGuest,
				"l2_isolation":      m.L2Isolation,
			}, nil
		},
	}}
}

type firewallGroupDataSource struct {
	lookupDataSource[firewallGroupKitModel, ui.FirewallGroup]
}

func (d *firewallGroupDataSource) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_firewall_group"
}

func NewFirewallGroupDataSource() datasource.DataSource {
	return &firewallGroupDataSource{lookupDataSource[firewallGroupKitModel, ui.FirewallGroup]{
		subject: "Firewall Group",
		schema:  datasource_firewall_group.FirewallGroupDsDataSourceSchema,
		kit: func() (resource.ResourceWithConfigure, *resourcekit.Resource[firewallGroupKitModel, ui.FirewallGroup]) {
			r := newFirewallGroupKitResource()
			return r, &r.Resource
		},
		keys: []lookupKey[ui.FirewallGroup]{
			{name: "name", value: func(s *ui.FirewallGroup) string { return util.OrZero(s.Name) }},
		},
		values: func(
			_ context.Context, m *firewallGroupKitModel, _ *ui.FirewallGroup,
		) (map[string]attr.Value, diag.Diagnostics) {
			return map[string]attr.Value{"name": m.Name, "type": m.Type, "members": m.Members}, nil
		},
	}}
}

type wanDataSource struct {
	lookupDataSource[wanKitModel, ui.Network]
}

func (d *wanDataSource) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_wan"
}

func NewWANDataSource() datasource.DataSource {
	return &wanDataSource{lookupDataSource[wanKitModel, ui.Network]{
		subject: "WAN Network",
		schema:  datasource_wan.WanDsDataSourceSchema,
		kit: func() (resource.ResourceWithConfigure, *resourcekit.Resource[wanKitModel, ui.Network]) {
			r := newWANKitResource()
			return r, &r.Resource
		},
		keys: []lookupKey[ui.Network]{
			{name: "name", value: func(s *ui.Network) string { return util.OrZero(s.Name) }},
			{name: "networkgroup", value: func(s *ui.Network) string { return util.OrZero(s.WANNetworkGroup) }},
		},
		values: func(_ context.Context, m *wanKitModel, _ *ui.Network) (map[string]attr.Value, diag.Diagnostics) {
			return map[string]attr.Value{
				"name":               m.Name,
				"networkgroup":       m.Networkgroup,
				"enabled":            m.Enabled,
				"type":               m.Type,
				"type_v6":            m.TypeV6,
				"setting_preference": m.SettingPreference,
				"ip_aliases":         m.IPAliases,
				"vlan":               m.VLAN,
				"dns":                m.DNS,
				"load_balance":       m.LoadBalance,
			}, nil
		},
	}}
}

type vpnServerDataSource struct {
	lookupDataSource[vpnServerKitModel, ui.Network]
}

func (d *vpnServerDataSource) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_vpn_server"
}

func NewVPNServerDataSource() datasource.DataSource {
	return &vpnServerDataSource{lookupDataSource[vpnServerKitModel, ui.Network]{
		subject: "VPN Server",
		schema:  datasource_vpn_server.VpnServerDsDataSourceSchema,
		kit: func() (resource.ResourceWithConfigure, *resourcekit.Resource[vpnServerKitModel, ui.Network]) {
			r := newVPNServerKitResource()
			return r, &r.Resource
		},
		keys: []lookupKey[ui.Network]{
			{name: "name", value: func(s *ui.Network) string { return util.OrZero(s.Name) }},
		},
		// The resource's list returns every network, so filter here.
		keep: func(s *ui.Network) bool { return util.OrZero(s.Purpose) == ui.PurposeUserVPN },
		values: func(
			_ context.Context, m *vpnServerKitModel, _ *ui.Network,
		) (map[string]attr.Value, diag.Diagnostics) {
			var diags diag.Diagnostics
			return map[string]attr.Value{
				"name":             m.Name,
				"enabled":          m.Enabled,
				"subnet":           m.Subnet,
				"radiusprofile_id": m.RadiusprofileID,
				"dns":              m.DNS,
				"wan":              m.WAN,
				"l2tp":             objectSubset(&diags, m.L2TP, vpnServerDataSourceL2TPModel{}.AttributeTypes()),
				"openvpn":          objectSubset(&diags, m.Openvpn, vpnServerDataSourceOpenVPNModel{}.AttributeTypes()),
				"wireguard":        objectSubset(&diags, m.Wireguard, vpnServerDataSourceWireguardModel{}.AttributeTypes()),
			}, diags
		},
	}}
}

// The three blocks a VPN server has per type, without their keys and certificates.
type vpnServerDataSourceL2TPModel struct {
	AllowWeakCiphers types.Bool `tfsdk:"allow_weak_ciphers"`
}

func (vpnServerDataSourceL2TPModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{"allow_weak_ciphers": types.BoolType}
}

type vpnServerDataSourceOpenVPNModel struct {
	Mode             types.String `tfsdk:"mode"`
	EncryptionCipher types.String `tfsdk:"encryption_cipher"`
	Port             types.Int64  `tfsdk:"port"`
}

func (vpnServerDataSourceOpenVPNModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"mode": types.StringType, "encryption_cipher": types.StringType, "port": types.Int64Type,
	}
}

type vpnServerDataSourceWireguardModel struct {
	PublicKey types.String `tfsdk:"public_key"`
	Port      types.Int64  `tfsdk:"port"`
}

func (vpnServerDataSourceWireguardModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{"public_key": types.StringType, "port": types.Int64Type}
}
