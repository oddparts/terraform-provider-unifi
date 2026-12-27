package unifi

import (
	"context"
	"crypto/rand"
	"encoding/base64"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &vpnServerResource{}
	_ resource.ResourceWithImportState = &vpnServerResource{}
	_ resource.ResourceWithIdentity    = &vpnServerResource{}
)

// Ensure provider defined types fully satisfy list interfaces.
var (
	_ list.ListResource              = &vpnServerResource{}
	_ list.ListResourceWithConfigure = &vpnServerResource{}
)

// vpnServerResource defines the resource implementation. The kit provides CRUD
// and both mappers; what stays is the schema, identity schema, ValidateConfig, and the helpers the descriptor calls.
type vpnServerResource struct {
	resourcekit.Resource[vpnServerKitModel, unifi.Network]
}

// vpnServerWireguardModel describes the WireGuard-specific server configuration.
type vpnServerWireguardModel struct {
	PrivateKey types.String `tfsdk:"private_key"`
	PublicKey  types.String `tfsdk:"public_key"`
	Port       types.Int64  `tfsdk:"port"`
}

func newVPNServerKitResource() *vpnServerResource {
	r := &vpnServerResource{}
	r.Spec = vpnServerKitSpec()
	r.SchemaSpec = vpnServerKitSchema()
	r.ListSurface = vpnServerKitList()
	return r
}

func NewVPNServerResource() resource.Resource { return newVPNServerKitResource() }

func NewVPNServerListResource() list.ListResource { return newVPNServerKitResource() }

// vpnServerDNSModel describes the DNS configuration for VPN clients.
type vpnServerDNSModel struct {
	Enabled types.Bool `tfsdk:"enabled"`
	Servers types.List `tfsdk:"servers"`
}

func (m vpnServerDNSModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled": types.BoolType,
		"servers": types.ListType{ElemType: types.StringType},
	}
}

// vpnServerWANModel describes the WAN binding configuration shared across VPN types.
type vpnServerWANModel struct {
	IP        types.String `tfsdk:"ip"`
	Interface types.String `tfsdk:"interface"`
}

func (m vpnServerWANModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"ip":        types.StringType,
		"interface": types.StringType,
	}
}

func (m vpnServerWireguardModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"private_key": types.StringType,
		"public_key":  types.StringType,
		"port":        types.Int64Type,
	}
}

// vpnServerL2TPModel describes the L2TP-specific server configuration.
type vpnServerL2TPModel struct {
	AllowWeakCiphers types.Bool   `tfsdk:"allow_weak_ciphers"`
	PreSharedKey     types.String `tfsdk:"pre_shared_key"`
}

func (m vpnServerL2TPModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"allow_weak_ciphers": types.BoolType,
		"pre_shared_key":     types.StringType,
	}
}

// vpnServerOpenVPNModel describes the Openvpn-specific server configuration.
type vpnServerOpenVPNModel struct {
	Port             types.Int64  `tfsdk:"port"`
	Mode             types.String `tfsdk:"mode"`
	EncryptionCipher types.String `tfsdk:"encryption_cipher"`
	ServerCrt        types.String `tfsdk:"server_crt"`
	ServerKey        types.String `tfsdk:"server_key"`
	DhKey            types.String `tfsdk:"dh_key"`
	SharedClientKey  types.String `tfsdk:"shared_client_key"`
	SharedClientCrt  types.String `tfsdk:"shared_client_crt"`
	AuthKey          types.String `tfsdk:"auth_key"`
	CaCrt            types.String `tfsdk:"ca_crt"`
	CaKey            types.String `tfsdk:"ca_key"`
}

func (m vpnServerOpenVPNModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"port":              types.Int64Type,
		"mode":              types.StringType,
		"encryption_cipher": types.StringType,
		"server_crt":        types.StringType,
		"server_key":        types.StringType,
		"dh_key":            types.StringType,
		"shared_client_key": types.StringType,
		"shared_client_crt": types.StringType,
		"auth_key":          types.StringType,
		"ca_crt":            types.StringType,
		"ca_key":            types.StringType,
	}
}

// IdentitySchema implements [resource.ResourceWithIdentity].
func (r *vpnServerResource) IdentitySchema(
	_ context.Context,
	_ resource.IdentitySchemaRequest,
	resp *resource.IdentitySchemaResponse,
) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{
				RequiredForImport: true,
			},
		},
	}
}

func (r *vpnServerResource) Configure(
	ctx context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}

	r.Spec.Backend = vpnServerKitBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

// generateWireGuardPrivateKey returns a fresh base64-encoded Curve25519 private
// key: the controller rejects WireGuard server creation with no key (api.err.WireguardMissingPrivateKey), so the provider supplies one when the user doesn't.
func generateWireGuardPrivateKey() (string, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	// Curve25519 clamping, per the WireGuard key format.
	key[0] &= 248
	key[31] &= 127
	key[31] |= 64
	return base64.StdEncoding.EncodeToString(key[:]), nil
}

// The functions below are the halves this resource's policy claims name (the
// compiler can't check that a Terraform member maps to several observed fields).
// The type-specific ones switch on network.VPNType, set by modelToNetwork and read back by networkToModel -- one vocabulary, both directions.

// vpnServerLocalPortToNetwork writes whichever type's port is configured into
// the one observed local_port; the schema exposes it per-type, so only one of the two members is ever set.
func vpnServerLocalPortToNetwork(port types.Int64, network *unifi.Network) {
	network.LocalPort = port.ValueInt64Pointer()
}

// vpnServerLocalPortFromNetwork reads local_port back. The caller places it
// under the block belonging to the type the controller reports.
func vpnServerLocalPortFromNetwork(network *unifi.Network) types.Int64 {
	return types.Int64PointerValue(network.LocalPort)
}

// vpnServerWANIPToNetwork writes wan.ip into the field belonging to the
// configured VPN type; an unnamed type writes nothing, matching the prior switch.
func vpnServerWANIPToNetwork(ip types.String, network *unifi.Network) {
	switch vpnServerType(network) {
	case "wireguard-server":
		network.WireguardLocalWANIP = ip.ValueStringPointer()
	case "l2tp-server":
		network.L2TpLocalWANIP = ip.ValueStringPointer()
	case "openvpn-server":
		network.OpenVPNLocalWANIP = ip.ValueStringPointer()
	}
}

// vpnServerWANIPFromNetwork reads wan.ip from whichever of the three is set.
func vpnServerWANIPFromNetwork(network *unifi.Network) types.String {
	switch vpnServerType(network) {
	case "wireguard-server":
		return types.StringPointerValue(network.WireguardLocalWANIP)
	case "l2tp-server":
		return types.StringPointerValue(network.L2TpLocalWANIP)
	case "openvpn-server":
		return types.StringPointerValue(network.OpenVPNLocalWANIP)
	}
	return types.StringPointerValue(nil)
}

// vpnServerWANInterfaceToNetwork writes wan.interface into the field belonging
// to the configured VPN type.
func vpnServerWANInterfaceToNetwork(iface types.String, network *unifi.Network) {
	switch vpnServerType(network) {
	case "wireguard-server":
		network.WireguardInterface = iface.ValueStringPointer()
	case "l2tp-server":
		network.L2TpInterface = iface.ValueStringPointer()
	case "openvpn-server":
		network.OpenVPNInterface = iface.ValueStringPointer()
	}
}

// vpnServerWANInterfaceFromNetwork reads wan.interface from whichever of the
// three is set.
func vpnServerWANInterfaceFromNetwork(network *unifi.Network) types.String {
	switch vpnServerType(network) {
	case "wireguard-server":
		return types.StringPointerValue(network.WireguardInterface)
	case "l2tp-server":
		return types.StringPointerValue(network.L2TpInterface)
	case "openvpn-server":
		return types.StringPointerValue(network.OpenVPNInterface)
	}
	return types.StringPointerValue(nil)
}

// vpnServerDNSServersToNetwork distributes dns.servers positionally into the
// four observed slots without clearing the ones it does not use -- that half
// is vpnServerDNSServersClearDropped's job, since it needs to know what the
// controller currently holds, which this function is never given. This
// attribute has no size validator, unlike network's dhcp_server
// (SizeAtMost(4)) and vpn_client's wireguard (SizeBetween(1,2)), so a fifth
// server is silently accepted and dropped -- known, not fixed, since the
// bound would be a public schema change.
func vpnServerDNSServersToNetwork(dnsServers []string, network *unifi.Network) {
	if len(dnsServers) > 0 {
		network.DHCPDDNS1 = util.Ptr(dnsServers[0])
	}
	if len(dnsServers) > 1 {
		network.DHCPDDNS2 = util.Ptr(dnsServers[1])
	}
	if len(dnsServers) > 2 {
		network.DHCPDDNS3 = util.Ptr(dnsServers[2])
	}
	if len(dnsServers) > 3 {
		network.DHCPDDNS4 = util.Ptr(dnsServers[3])
	}
}

// vpnServerDNSServersClearDropped mutates current's dhcpd_dns_N slots to an
// explicit "" for any position newServers no longer reaches but current
// still fills, and reports the wire names it changed.
//
// This exists apart from vpnServerDNSServersToNetwork because the kit's
// Update merges the plan onto state before any hook runs, so by the time
// Encode sees dns.servers it already holds the plan's shortened list --
// nothing at that point still knows what the controller had. current is
// built from the prior model the kit hands BeforeSend, for exactly that reason.
//
// A position neither side ever fills is left at its current Go value (nil,
// if current never held one) and reported nowhere: go-unifi's masked write
// synthesizes JSON null for a nil pointer named in the mask, and null is not
// "leave alone" -- so a slot with nothing to clear must stay off whatever
// list of wires the caller is about to write.
func vpnServerDNSServersClearDropped(newServers []string, current *unifi.Network) []string {
	slots := []**string{
		&current.DHCPDDNS1, &current.DHCPDDNS2, &current.DHCPDDNS3, &current.DHCPDDNS4,
	}
	wires := [4]string{"dhcpd_dns_1", "dhcpd_dns_2", "dhcpd_dns_3", "dhcpd_dns_4"}
	var dropped []string
	for i, slot := range slots {
		if i < len(newServers) {
			continue // the new list still covers this slot.
		}
		if *slot != nil && **slot != "" {
			*slot = util.Ptr("")
			dropped = append(dropped, wires[i])
		}
	}
	return dropped
}

// vpnServerDNSServersFromNetwork collects dns.servers from the four observed
// slots, keeping only non-empty ones; pairing with the write above compacts,
// so a lone slot-two value reads back as the first element.
//
// configured reports whether the prior config named dns.servers at all, even
// as an empty list -- vpnServerDNSServersTouched's own "explicit list,
// including [], is authoritative" rule, applied here on the read side. Four
// empty slots read back as null when servers was never part of this config
// (nothing to elide), or as an empty, non-null list when it was: dns.servers
// is Optional, not Computed, so a null read for a `[]` config would disagree
// with the config on every later plan.
func vpnServerDNSServersFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *unifi.Network,
	configured bool,
) types.List {
	servers := collectNonEmptyStringPointers(
		network.DHCPDDNS1, network.DHCPDDNS2, network.DHCPDDNS3, network.DHCPDDNS4,
	)
	if len(servers) == 0 {
		if !configured {
			return types.ListNull(types.StringType)
		}
		servers = []string{}
	}
	list, d := types.ListValueFrom(ctx, types.StringType, servers)
	diags.Append(d...)
	return list
}

// vpnServerType is the controller's own name for which VPN a network serves,
// empty when it names none.
func vpnServerType(network *unifi.Network) string {
	if network.VPNType == nil {
		return ""
	}
	return *network.VPNType
}

// ValidateConfig warns when the configuration sets a value the controller will
// not receive for this kind of network: go-unifi serializes a Network through
// one of seven per-purpose structs, and any field the chosen one omits is
// discarded with no diagnostic at any layer -- 62 of this provider's attributes
// can be set and never arrive. At plan time, so a still-unknown attribute goes unreported (a miss, not a false alarm).
func (r *vpnServerResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var model vpnServerKitModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	network, diags := r.Spec.ToSDK(ctx, &model)
	// A configuration this mapper can't build is a problem the apply will report
	// properly; warning about its fields here would just be noise on top of a real error.
	if diags.HasError() || network == nil {
		return
	}
	// BeforeSend sets purpose and vpn_type, which droppedOnWrite needs to choose
	// an encoder; ToSDK alone hands it a Network with no purpose, encoding to an error instead of a field list.
	// No prior state exists at plan time either, so the zero model stands in
	// here the same way Create's does.
	var noPrior vpnServerKitModel
	if diags := r.Spec.BeforeSend(ctx, &model, &model, noPrior, network, nil); diags.HasError() {
		return
	}
	resp.Diagnostics.Append(droppedOnWrite("remote-user VPN", network)...)
}

// This assertion is the guard, not decoration: the framework only calls
// ValidateConfig if the type satisfies this interface, so a mistyped signature would otherwise silently drop the warning above.
var _ resource.ResourceWithValidateConfig = &vpnServerResource{}
