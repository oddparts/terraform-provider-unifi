package unifi

import (
	"context"
	"crypto/rand"
	"encoding/base64"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/go-unifi/unifi"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                     = &vpnServerResource{}
	_ resource.ResourceWithImportState      = &vpnServerResource{}
	_ resource.ResourceWithIdentity         = &vpnServerResource{}
	_ resource.ResourceWithModifyPlan       = &vpnServerResource{}
	_ resource.ResourceWithConfigValidators = &vpnServerResource{}
)

// Ensure provider defined types fully satisfy list interfaces.
var (
	_ list.ListResource              = &vpnServerResource{}
	_ list.ListResourceWithConfigure = &vpnServerResource{}
)

// vpnServerResource defines the resource implementation. The kit provides CRUD
// and both mappers; what stays is the schema, identity schema, ModifyPlan, and the helpers the descriptor calls.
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
		Version: r.SchemaSpec.IdentityVersion,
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
	r.Spec.Patch = vpnServerPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

func (r *vpnServerResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("wireguard"), path.MatchRoot("l2tp"), path.MatchRoot("openvpn")),
	}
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

// vpnServerLocalPortToNetwork writes whichever type's port is configured into
// the one observed local_port.
func vpnServerLocalPortToNetwork(port types.Int64, p *unifi.UserVPNPatch) {
	if !port.IsNull() && !port.IsUnknown() {
		p.LocalPort = unifi.Set(port.ValueInt64())
	}
}

// vpnServerLocalPortFromNetwork reads local_port back. The caller places it
// under the block belonging to the type the controller reports.
func vpnServerLocalPortFromNetwork(network *unifi.Network) types.Int64 {
	return types.Int64PointerValue(network.LocalPort)
}

// vpnServerWANIPToNetwork writes wan.ip into the field belonging to the
// configured VPN type.
func vpnServerWANIPToNetwork(kind string, ip types.String, p *unifi.UserVPNPatch) {
	switch kind {
	case "wireguard-server":
		setNonEmpty(&p.WireguardLocalWANIP, ip)
	case "l2tp-server":
		setNonEmpty(&p.L2TpLocalWANIP, ip)
	case "openvpn-server":
		setNonEmpty(&p.OpenVPNLocalWANIP, ip)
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
func vpnServerWANInterfaceToNetwork(kind string, iface types.String, p *unifi.UserVPNPatch) {
	switch kind {
	case "wireguard-server":
		setNonEmpty(&p.WireguardInterface, iface)
	case "l2tp-server":
		setNonEmpty(&p.L2TpInterface, iface)
	case "openvpn-server":
		setNonEmpty(&p.OpenVPNInterface, iface)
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
// four observed slots, and empties each slot that before filled and servers no
// longer reaches.
func vpnServerDNSServersToNetwork(servers, before []string, p *unifi.UserVPNPatch) {
	for i, slot := range []*unifi.Opt[string]{&p.DHCPDDNS1, &p.DHCPDDNS2, &p.DHCPDDNS3, &p.DHCPDDNS4} {
		switch {
		case i < len(servers):
			*slot = unifi.Set(servers[i])
		case i < len(before):
			*slot = unifi.Set("")
		}
	}
}

// vpnServerDNSServersFromNetwork collects dns.servers from the four observed
// slots, keeping only non-empty ones; pairing with the write above compacts,
// so a lone slot-two value reads back as the first element.
//
// configured reports whether the prior config named dns.servers at all, even
// as an empty list. Four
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

// ModifyPlan replaces the server when its type changes: the defaults of the new
// type's block, its port among them, apply only to a create. A new private key
// makes a new public one.
func (r *vpnServerResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	r.Resource.ModifyPlan(ctx, req, resp)
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	for _, kind := range []string{"wireguard", "l2tp", "openvpn"} {
		var held, planned types.Object
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(kind), &held)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(kind), &planned)...)
		if !held.IsNull() && planned.IsNull() {
			resp.RequiresReplace.Append(path.Root(kind))
		}
	}

	block := path.Root("wireguard")
	var held, planned types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, block.AtName("private_key"), &held)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, block.AtName("private_key"), &planned)...)
	if !planned.IsNull() && !planned.Equal(held) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, block.AtName("public_key"), types.StringUnknown())...)
	}
}
