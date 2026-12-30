package unifi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// dhcpBootModel describes the DHCP boot configuration.
type dhcpBootModel struct {
	Enabled  types.Bool   `tfsdk:"enabled"`
	Server   types.String `tfsdk:"server"`
	Filename types.String `tfsdk:"filename"`
}

func (m dhcpBootModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled":  types.BoolType,
		"server":   types.StringType,
		"filename": types.StringType,
	}
}

// winsModel describes the WINS configuration.
type winsModel struct {
	Enabled   types.Bool `tfsdk:"enabled"`
	Addresses types.List `tfsdk:"addresses"`
}

func (m winsModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled":   types.BoolType,
		"addresses": types.ListType{ElemType: types.StringType},
	}
}

// dhcpServerModel describes the DHCP server configuration.
type dhcpServerModel struct {
	Boot              types.Object         `tfsdk:"boot"`
	Enabled           types.Bool           `tfsdk:"enabled"`
	Start             types.String         `tfsdk:"start"`
	Stop              types.String         `tfsdk:"stop"`
	GatewayEnabled    types.Bool           `tfsdk:"gateway_enabled"`
	ConflictChecking  types.Bool           `tfsdk:"conflict_checking"`
	NtpEnabled        types.Bool           `tfsdk:"ntp_enabled"`
	TimeOffsetEnabled types.Bool           `tfsdk:"time_offset_enabled"`
	DnsEnabled        types.Bool           `tfsdk:"dns_enabled"`
	Leasetime         timetypes.GoDuration `tfsdk:"leasetime"`
	Wins              types.Object         `tfsdk:"wins"`
	WpadUrl           types.String         `tfsdk:"wpad_url"`
	TftpServer        types.String         `tfsdk:"tftp_server"`
	UnifiController   types.String         `tfsdk:"unifi_controller"`
	DnsServers        types.List           `tfsdk:"dns_servers"`
	NtpServers        types.List           `tfsdk:"ntp_servers"`
}

func (m dhcpServerModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"boot":                types.ObjectType{AttrTypes: dhcpBootModel{}.AttributeTypes()},
		"enabled":             types.BoolType,
		"start":               types.StringType,
		"stop":                types.StringType,
		"gateway_enabled":     types.BoolType,
		"conflict_checking":   types.BoolType,
		"ntp_enabled":         types.BoolType,
		"time_offset_enabled": types.BoolType,
		"dns_enabled":         types.BoolType,
		"leasetime":           timetypes.GoDurationType{},
		"wins":                types.ObjectType{AttrTypes: winsModel{}.AttributeTypes()},
		"wpad_url":            types.StringType,
		"tftp_server":         types.StringType,
		"unifi_controller":    types.StringType,
		"dns_servers":         types.ListType{ElemType: types.StringType},
		"ntp_servers":         types.ListType{ElemType: types.StringType},
	}
}

type natOutboundIPAddressesModel struct {
	IPAddress       types.String `tfsdk:"ip_address"`        // ^(([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])\.){3}([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])$|^$
	IPAddressPool   types.List   `tfsdk:"ip_address_pool"`   // ^(([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])\.){3}([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])$|^(([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])\.){3}([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])-(([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])\.){3}([0-9]|[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5])$
	Mode            types.String `tfsdk:"mode"`              // all|ip_address|ip_address_pool
	WANNetworkGroup types.String `tfsdk:"wan_network_group"` // WAN[2-9]?
}

func (d natOutboundIPAddressesModel) AttributeTypes() map[string]attr.Type {
	return natOutboundIPAddresses()
}

func natOutboundIPAddresses() map[string]attr.Type {
	return map[string]attr.Type{
		"ip_address":        types.StringType,
		"ip_address_pool":   types.ListType{ElemType: types.StringType},
		"mode":              types.StringType,
		"wan_network_group": types.StringType,
	}
}

// dhcpGuardingModel describes the DHCP guarding configuration.
type dhcpGuardingModel struct {
	Enabled types.Bool `tfsdk:"enabled"`
	Servers types.List `tfsdk:"servers"`
}

func (m dhcpGuardingModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled": types.BoolType,
		"servers": types.ListType{ElemType: types.StringType},
	}
}

// dhcpRelayModel describes the DHCP relay configuration.
type dhcpRelayModel struct {
	Enabled types.Bool `tfsdk:"enabled"`
	Servers types.List `tfsdk:"servers"`
}

func (d dhcpRelayModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled": types.BoolType,
		"servers": types.ListType{ElemType: types.StringType},
	}
}

// dhcpV6ServerModel describes the DHCPv6 server configuration.
type dhcpV6ServerModel struct {
	Enabled    types.Bool   `tfsdk:"enabled"`
	DNSAuto    types.Bool   `tfsdk:"dns_auto"`
	DNSServers types.List   `tfsdk:"dns_servers"`
	Lease      types.Int64  `tfsdk:"lease"`
	Start      types.String `tfsdk:"start"`
	Stop       types.String `tfsdk:"stop"`
}

func (m dhcpV6ServerModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled":     types.BoolType,
		"dns_auto":    types.BoolType,
		"dns_servers": types.ListType{ElemType: types.StringType},
		"lease":       types.Int64Type,
		"start":       types.StringType,
		"stop":        types.StringType,
	}
}

// planBoolAt reads a bool from the plan, treating null and unknown as false.
func planBoolAt(
	ctx context.Context,
	plan tfsdk.Plan,
	p path.Path,
	diags *diag.Diagnostics,
) bool {
	var v types.Bool
	diags.Append(plan.GetAttribute(ctx, p, &v)...)
	return v.ValueBool()
}

func (r *networkKitResource) ConfigValidators(
	_ context.Context,
) []resource.ConfigValidator {
	return []resource.ConfigValidator{&networkPurposeAliasConfigValidator{}}
}

// networkPurposeAliasConfigValidator refuses a config that sets third_party_gateway
// and purpose to disagree: both write the controller's single Purpose field, so a
// disagreeing pair can't be satisfied. Leaving either side unset is not a conflict: the unset one is derived.
type networkPurposeAliasConfigValidator struct{}

func (v *networkPurposeAliasConfigValidator) Description(_ context.Context) string {
	return "third_party_gateway and purpose must agree: a third-party gateway network is always vlan-only"
}

func (v *networkPurposeAliasConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v *networkPurposeAliasConfigValidator) ValidateResource(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var thirdParty types.Bool
	var purpose types.String
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("third_party_gateway"), &thirdParty)...)
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("purpose"), &purpose)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Unknown means an expression this validator can't resolve; null means it's
	// left to be derived -- neither is treated as a conflict.
	if thirdParty.IsNull() || thirdParty.IsUnknown() ||
		purpose.IsNull() || purpose.IsUnknown() {
		return
	}
	if thirdParty.ValueBool() == (purpose.ValueString() == ui.PurposeVLANOnly) {
		return
	}
	resp.Diagnostics.AddError(
		"Conflicting network purpose",
		fmt.Sprintf(
			"third_party_gateway = %t and purpose = %q cannot both hold: the "+
				"controller stores one purpose per network, and a third-party "+
				"gateway network is always %q.\n\n"+
				"Set third_party_gateway = %t, or change purpose to %q, or drop "+
				"one of them and let it be derived from the other.",
			thirdParty.ValueBool(), purpose.ValueString(), ui.PurposeVLANOnly,
			purpose.ValueString() == ui.PurposeVLANOnly, ui.PurposeVLANOnly,
		),
	)
}

// ModifyPlan forces setting_preference to "manual" when the plan enables a
// field the controller only honors under "manual" -- on "auto" it silently
// discards dhcpguard_enabled, igmp_snooping and the dhcpd dns/ntp/time-offset
// toggles (and disables dhcp_relay by re-enabling its own DHCP server), so the
// post-apply read would otherwise contradict the plan. Only a true value forces
// the switch; an explicit setting_preference is always respected.
func (r *networkKitResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	defer resourcekit.KeepPriorWhenUnchanged(req, resp)
	if req.Plan.Raw.IsNull() {
		return // resource is being destroyed
	}
	r.planPurpose(ctx, req, resp)
	r.planIgnored(ctx, req, resp)
	// planGuestZone has to see the purpose that will be written.
	req.Plan = resp.Plan
	r.planGuestZone(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	var configPref types.String
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("setting_preference"), &configPref)...)
	if resp.Diagnostics.HasError() || !configPref.IsNull() {
		return // user set it explicitly: respect their choice
	}

	needsManual := planBoolAt(ctx, req.Plan, path.Root("igmp_snooping"), &resp.Diagnostics) ||
		planBoolAt(ctx, req.Plan,
			path.Root("dhcp_relay").AtName("enabled"), &resp.Diagnostics) ||
		planBoolAt(ctx, req.Plan,
			path.Root("dhcp_guarding").AtName("enabled"), &resp.Diagnostics) ||
		planBoolAt(ctx, req.Plan,
			path.Root("dhcp_server").AtName("dns_enabled"), &resp.Diagnostics) ||
		planBoolAt(ctx, req.Plan,
			path.Root("dhcp_server").AtName("ntp_enabled"), &resp.Diagnostics) ||
		planBoolAt(ctx, req.Plan,
			path.Root("dhcp_server").AtName("time_offset_enabled"), &resp.Diagnostics)

	if resp.Diagnostics.HasError() || !needsManual {
		return
	}

	resp.Diagnostics.Append(
		resp.Plan.SetAttribute(
			ctx,
			path.Root("setting_preference"),
			types.StringValue("manual"),
		)...)
}

// planPurpose makes the attribute the configuration leaves out follow the
// other: purpose and third_party_gateway are one member on the controller.
func (r *networkKitResource) planPurpose(
	ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse,
) {
	var config, plan netModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	purpose, thirdParty := config.Purpose, config.ThirdPartyGateway
	switch {
	case !purpose.IsNull() && thirdParty.IsNull():
		thirdParty = types.BoolValue(purpose.ValueString() == ui.PurposeVLANOnly)
		if purpose.IsUnknown() {
			thirdParty = types.BoolUnknown()
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("third_party_gateway"), thirdParty)...)
	case purpose.IsNull() && !thirdParty.IsNull():
		switch {
		case thirdParty.IsUnknown():
			purpose = types.StringUnknown()
		case thirdParty.ValueBool():
			purpose = types.StringValue(ui.PurposeVLANOnly)
		case plan.Purpose.ValueString() == ui.PurposeVLANOnly:
			purpose = types.StringValue(ui.PurposeCorporate)
		default:
			return
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("purpose"), purpose)...)
	}
}

// planIgnored judges what a VLAN-only network ignores by the planned purpose. It
// refuses to turn internet access off there, as the network would keep it. One
// that state already shows as off only gets the warning.
func (r *networkKitResource) planIgnored(
	ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse,
) {
	var config, plan, prior netModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	}
	if resp.Diagnostics.HasError() || plan.Purpose.ValueString() != ui.PurposeVLANOnly {
		return
	}
	off := types.BoolValue(false)
	if config.InternetAccess.Equal(off) &&
		(prior.Purpose.ValueString() != ui.PurposeVLANOnly || !prior.InternetAccess.Equal(off)) {
		resp.Diagnostics.AddAttributeError(path.Root("internet_access"), "Cannot Turn Internet Access Off",
			"The controller does not route a VLAN-only network and ignores internet_access there, so its clients "+
				"would keep the access their gateway gives them. Remove internet_access and block the network on "+
				"that gateway, or use another purpose.")
		return
	}
	if config.Purpose.IsNull() && !config.ThirdPartyGateway.ValueBool() {
		config.Purpose = plan.Purpose // ValidateConfig took it for a corporate one
		resp.Diagnostics.Append(r.ignored(ctx, &config)...)
	}
}

// networkPurposeFromNetwork computes both released attributes from the one
// observed field; an empty controller purpose reads back as corporate, which is what it means.
func networkPurposeFromNetwork(network *ui.Network) (types.String, types.Bool) {
	purpose := types.StringValue(ui.PurposeCorporate)
	if util.OrZero(network.Purpose) != "" {
		purpose = types.StringValue(util.OrZero(network.Purpose))
	}
	return purpose, types.BoolValue(util.OrZero(network.Purpose) == ui.PurposeVLANOnly)
}

// networkDHCPGuardingServersFromNetwork collects the three observed slots back
// into the one released list, keeping only the non-empty ones.
func networkDHCPGuardingServersFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.List {
	return stringListOrNull(ctx, diags, collectNonEmptyStrings(
		util.OrZero(network.DHCPDIP1), util.OrZero(network.DHCPDIP2), util.OrZero(network.DHCPDIP3),
	))
}

// networkDHCPServerDNSFromNetwork collects the four observed slots back into
// the one released list, keeping only the non-empty ones (compacted).
func networkDHCPServerDNSFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.List {
	return stringListOrNull(ctx, diags, collectNonEmptyStringPointers(
		network.DHCPDDNS1, network.DHCPDDNS2, network.DHCPDDNS3, network.DHCPDDNS4,
	))
}

// networkDHCPV6ServerDNSFromNetwork collects the four observed slots back into
// the one released list, keeping only the non-empty ones.
func networkDHCPV6ServerDNSFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.List {
	return stringListOrNull(ctx, diags, collectNonEmptyStringPointers(
		network.DHCPDV6DNS1, network.DHCPDV6DNS2,
		network.DHCPDV6DNS3, network.DHCPDV6DNS4,
	))
}

// networkNTPServersFromNetwork collects the two observed slots back into the
// one released list, keeping only the non-empty ones (compacted).
func networkNTPServersFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.List {
	return stringListOrNull(ctx, diags, collectNonEmptyStringPointers(
		network.DHCPDNtp1, network.DHCPDNtp2,
	))
}

// networkWINSFromNetwork reads dhcp_server.wins back from the enable flag and
// the two address slots, the addresses compacted.
func networkWINSFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.Object {
	value := winsModel{
		Enabled: types.BoolValue(util.OrZero(network.DHCPDWinsEnabled)),
		Addresses: stringListOrNull(ctx, diags, collectNonEmptyStringPointers(
			network.DHCPDWins1, network.DHCPDWins2,
		)),
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	diags.Append(d...)
	return object
}

// networkBootFromNetwork groups the three flat observed fields back into
// dhcp_server.boot, the empty string reading as absent for both strings.
func networkBootFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.Object {
	server := types.StringNull()
	if util.OrZero(network.DHCPDBootServer) != "" {
		server = types.StringValue(util.OrZero(network.DHCPDBootServer))
	}
	filename := types.StringNull()
	if network.DHCPDBootFilename != nil && *network.DHCPDBootFilename != "" {
		filename = types.StringValue(*network.DHCPDBootFilename)
	}
	value := dhcpBootModel{
		Enabled:  types.BoolValue(util.OrZero(network.DHCPDBootEnabled)),
		Server:   server,
		Filename: filename,
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	diags.Append(d...)
	return object
}

// ValidateConfig warns when the configuration sets a value the controller will
// not receive for this network's purpose: go-unifi creates a network through
// one of six per-purpose structs, and a vlan-only network silently discards 44
// of the 51 attributes this resource exposes (corporate and guest drop 4 each).
// At plan time, so a still-unknown attribute goes unreported -- a miss, not a false alarm.
func (r *networkKitResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var model netModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.ignored(ctx, &model)...)
}

func (r *networkKitResource) ignored(ctx context.Context, model *netModel) diag.Diagnostics {
	body, diags := r.Spec.PatchBody(ctx, model, nil)
	raw, err := json.Marshal(body)
	var network ui.Network
	if diags.HasError() || err != nil || json.Unmarshal(raw, &network) != nil {
		return nil
	}
	return droppedOnWrite(util.OrZero(network.Purpose)+" network", &network)
}
