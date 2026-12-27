package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/firewallcapability"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

type firewallPolicyKitResource struct {
	resourcekit.Resource[firewallPolicyKitModel, ui.FirewallPolicy]
}

var (
	_ resource.Resource                     = &firewallPolicyKitResource{}
	_ resource.ResourceWithImportState      = &firewallPolicyKitResource{}
	_ resource.ResourceWithIdentity         = &firewallPolicyKitResource{}
	_ resource.ResourceWithUpgradeState     = &firewallPolicyKitResource{}
	_ resource.ResourceWithConfigValidators = &firewallPolicyKitResource{}
	_ list.ListResource                     = &firewallPolicyKitResource{}
	_ list.ListResourceWithConfigure        = &firewallPolicyKitResource{}
)

func newFirewallPolicyKitResource() *firewallPolicyKitResource {
	r := &firewallPolicyKitResource{}
	r.Spec = firewallPolicyKitSpec()
	r.SchemaSpec = firewallPolicyKitSchema()
	r.ListSurface = firewallPolicyKitList()
	return r
}

func NewFirewallPolicyResource() resource.Resource { return newFirewallPolicyKitResource() }

func NewFirewallPolicyListResource() list.ListResource { return newFirewallPolicyKitResource() }

// firewallPolicyEndpointModel is the union of the source and destination block
// models. The controller doesn't store client_macs or match_mac on a
// destination, or web_domains on a source, so each side's object carries a
// subset; see firewallPolicySourceAttrTypes.
type firewallPolicyEndpointModel struct {
	ZoneID           types.String `tfsdk:"zone_id"`
	MatchingTarget   types.String `tfsdk:"matching_target"`
	NetworkIDs       types.List   `tfsdk:"network_ids"`
	ClientMACs       types.List   `tfsdk:"client_macs"`
	IPs              types.List   `tfsdk:"ips"`
	WebDomains       types.List   `tfsdk:"web_domains"`
	Port             types.String `tfsdk:"port"`
	PortGroupID      types.String `tfsdk:"port_group_id"`
	IPGroupID        types.String `tfsdk:"ip_group_id"`
	PortMatchingType types.String `tfsdk:"port_matching_type"`
	// Firmware-managed; round-tripped so updates keep it (a PUT that omits
	// source/destination matching_target_type is rejected with HTTP 400).
	MatchingTargetType types.String `tfsdk:"matching_target_type"`
	// Declared because omitting them reversed rules rather than losing settings:
	// the SDK emits all four without omitempty, so a missing value forces false --
	// and match_opposite_ips=true flips "block all but this list" into "block only this list".
	MatchMAC              types.Bool `tfsdk:"match_mac"`
	MatchOppositeIPs      types.Bool `tfsdk:"match_opposite_ips"`
	MatchOppositeNetworks types.Bool `tfsdk:"match_opposite_networks"`
	MatchOppositePorts    types.Bool `tfsdk:"match_opposite_ports"`
	// go-unifi v1.117's members. Only web_matching_type has published write
	// evidence; the rest are Computed-only and planned from prior state, so
	// the whole-object write sends back what the controller holds.
	MAC              types.String `tfsdk:"mac"`
	MACs             types.List   `tfsdk:"macs"`
	MACGroupID       types.String `tfsdk:"mac_group_id"`
	Regions          types.List   `tfsdk:"regions"`
	RADIUSUserIDs    types.List   `tfsdk:"radius_user_ids"`
	UlpUserIDs       types.List   `tfsdk:"ulp_user_ids"`
	UlpUserGroupIDs  types.List   `tfsdk:"ulp_user_group_ids"`
	WireguardUserIDs types.List   `tfsdk:"wireguard_user_ids"`
	Iid              types.String `tfsdk:"iid"`
	MatchOppositeIid types.Bool   `tfsdk:"match_opposite_iid"`
	WebGroupID       types.String `tfsdk:"web_group_id"`
	WebMatchingType  types.String `tfsdk:"web_matching_type"`
}

func (m firewallPolicyEndpointModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"zone_id":              types.StringType,
		"matching_target":      types.StringType,
		"network_ids":          types.ListType{ElemType: types.StringType},
		"client_macs":          types.ListType{ElemType: types.StringType},
		"ips":                  types.ListType{ElemType: types.StringType},
		"web_domains":          types.ListType{ElemType: types.StringType},
		"port":                 types.StringType,
		"port_group_id":        types.StringType,
		"ip_group_id":          types.StringType,
		"port_matching_type":   types.StringType,
		"matching_target_type": types.StringType,

		"match_mac":               types.BoolType,
		"match_opposite_ips":      types.BoolType,
		"match_opposite_networks": types.BoolType,
		"match_opposite_ports":    types.BoolType,

		"mac":                types.StringType,
		"macs":               types.ListType{ElemType: types.StringType},
		"mac_group_id":       types.StringType,
		"regions":            types.ListType{ElemType: types.StringType},
		"radius_user_ids":    types.ListType{ElemType: types.StringType},
		"ulp_user_ids":       types.ListType{ElemType: types.StringType},
		"ulp_user_group_ids": types.ListType{ElemType: types.StringType},
		"wireguard_user_ids": types.ListType{ElemType: types.StringType},
		"iid":                types.StringType,
		"match_opposite_iid": types.BoolType,
		"web_group_id":       types.StringType,
		"web_matching_type":  types.StringType,
	}
}

func (r *firewallPolicyKitResource) Configure(
	ctx context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}

	r.Spec.Backend = firewallPolicyKitBackend(client.ApiClient)
	// The schedule hook is wired here, next to Backend, because it needs the same
	// controller to read from -- through Backend.Read, so there's one way this resource fetches a policy.
	r.Spec.BeforeSend = firewallPolicyCarrySchedule(r.Spec.Backend.Read, client.Site)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

func (r *firewallPolicyKitResource) ConfigValidators(
	_ context.Context,
) []resource.ConfigValidator {
	return []resource.ConfigValidator{&firewallPolicyProtocolIPVersionConfigValidator{}}
}

//go:generate go run ../cmd/firewall-capability-gen -behavior ../provider-codegen/bootstrap/behavior.json -output ../internal/generated/firewallcapability/matrix_gen.go

// firewallPolicyProtocolAllowedForIPVersion answers whether the controller
// accepts protocol under ipVersion, read from the capability matrix generated
// out of the behaviour artifact (firewallcapability.Matrix). The matrix keys
// each protocol -- name or numeric form -- by ip_version, exactly as the
// go-unifi lane measured it against a live controller across 10.4.57, 10.5.67
// and 10.6.101. A pair the matrix never measured returns true: this provider
// narrows only what has been measured and never invents a verdict, so an
// unswept numeric protocol stays silent rather than permissive.
//
// The verdict keys on (protocol, ip_version) alone. It deliberately does not
// consider matching_target or zone kind: those gate a different field
// (a target not applicable to a zone), and folding them in here would reject
// configs the controller accepts on predefined zones. protocol's own derived
// vocabulary validator rejects a name the controller does not have -- so a
// non-existent name like "ipv6-icmp" (the controller's name is "icmpv6") is
// caught there, and correctly absent from this matrix.
func firewallPolicyProtocolAllowedForIPVersion(protocol, ipVersion string) bool {
	if accepted, measured := firewallcapability.Matrix[ipVersion+"|"+protocol]; measured {
		return accepted
	}
	return true
}

// firewallPolicyProtocolIPVersionConfigValidator pairs protocol with the
// declared ip_version, per the matrix measured in
// firewallPolicyProtocolAllowedForIPVersion. BOTH validates as the
// intersection: a BOTH policy only accepts a protocol valid under both
// IPV4 and IPV6, which is exactly the universal set, so BOTH needs no
// separate rule here -- it is whatever protocol is NOT in either
// version-only set.
type firewallPolicyProtocolIPVersionConfigValidator struct{}

func (v *firewallPolicyProtocolIPVersionConfigValidator) Description(_ context.Context) string {
	return "protocol must be valid for the declared ip_version"
}

func (v *firewallPolicyProtocolIPVersionConfigValidator) MarkdownDescription(
	ctx context.Context,
) string {
	return v.Description(ctx)
}

func (v *firewallPolicyProtocolIPVersionConfigValidator) ValidateResource(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var protocol types.String
	var ipVersion types.String
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("protocol"), &protocol)...)
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("ip_version"), &ipVersion)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if protocol.IsNull() || protocol.IsUnknown() || ipVersion.IsUnknown() {
		return
	}
	version := ipVersion.ValueString()
	if ipVersion.IsNull() {
		// ValidateResource sees the raw config, before the schema default
		// applies -- simulate it, since an unset ip_version still resolves
		// to IPV4 by the time the controller sees it.
		version = "IPV4"
	}
	if firewallPolicyProtocolAllowedForIPVersion(protocol.ValueString(), version) {
		return
	}
	resp.Diagnostics.AddError(
		"protocol not valid for ip_version",
		fmt.Sprintf(
			"protocol = %q is not accepted by the controller when ip_version = %q "+
				"(measured against UniFi Network 10.6.101). Use a protocol valid for "+
				"that IP version, its numeric form if one exists, or change ip_version.",
			protocol.ValueString(), version,
		),
	)
}

var _ resource.ConfigValidator = &firewallPolicyProtocolIPVersionConfigValidator{}

// firewallPolicyUpgradePortV0 rewrites a v0 source or destination port, stored
// as a number, to the v1 string. v0 modeled port as an integer, which dropped
// multi-port values (#286) and serialized portless endpoints as invalid "0"
// (#288), so 0 and null both mean "no port" and become null.
func firewallPolicyUpgradePortV0(state map[string]any) {
	for _, side := range []string{"source", "destination"} {
		endpoint, ok := state[side].(map[string]any)
		if !ok {
			continue
		}
		port, ok := endpoint["port"].(json.Number)
		if !ok {
			continue
		}
		n, err := port.Int64()
		switch {
		case err != nil:
			endpoint["port"] = port.String()
		case n == 0:
			endpoint["port"] = nil
		default:
			endpoint["port"] = strconv.FormatInt(n, 10)
		}
	}
}

// portToStringValue maps the API port string to a Terraform value: "" (portless)
// and historically "0" (older provider versions, #288) both map to null so plans stay clean.
func portToStringValue(p string) types.String {
	if p == "" || p == "0" {
		return types.StringNull()
	}
	return types.StringValue(p)
}

// firewallPolicyMatchingTargetType ensures a concrete matching_target_type for a
// specific (non-ANY) match: the controller rejects an empty type on an IP/NETWORK
// match (#293) when a source moves off ANY, and rejects "SPECIFIC" for a group
// reference via ip_group_id (#316), which always derives "OBJECT" instead. A controller-assigned "OBJECT"/"LIST" is preserved.
func firewallPolicyMatchingTargetType(matchingTarget, currentType, ipGroupID string) string {
	if ipGroupID != "" && currentType != "OBJECT" && currentType != "LIST" {
		return "OBJECT"
	}
	if matchingTarget != "" && matchingTarget != "ANY" &&
		(currentType == "" || currentType == "ANY") {
		return "SPECIFIC"
	}
	return currentType
}
