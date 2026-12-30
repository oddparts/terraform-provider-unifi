package unifi

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/generated/datasource_network"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ datasource.DataSource = &networkDataSource{}

func NewNetworkDataSource() datasource.DataSource {
	return &networkDataSource{}
}

// networkDataSource defines the data source implementation.
type networkDataSource struct {
	dataSourceWithClient
}

// networkDataSourceModel describes the data source data model.
type networkDataSourceModel struct {
	// Lookup keys
	ID   types.String `tfsdk:"id"`
	Site types.String `tfsdk:"site"`
	Name types.String `tfsdk:"name"`

	// Fields shared with resource (all Computed)
	Enabled                types.Bool   `tfsdk:"enabled"`
	AutoScale              types.Bool   `tfsdk:"auto_scale"`
	Subnet                 types.String `tfsdk:"subnet"`
	DomainName             types.String `tfsdk:"domain_name"`
	Vlan                   types.Int64  `tfsdk:"vlan"`
	NetworkIsolation       types.Bool   `tfsdk:"network_isolation"`
	SettingPreference      types.String `tfsdk:"setting_preference"`
	InternetAccess         types.Bool   `tfsdk:"internet_access"`
	IGMPSnooping           types.Bool   `tfsdk:"igmp_snooping"`
	MulticastDNS           types.Bool   `tfsdk:"multicast_dns"`
	GatewayType            types.String `tfsdk:"gateway_type"`
	IPv6InterfaceType      types.String `tfsdk:"ipv6_interface_type"`
	LteLAN                 types.Bool   `tfsdk:"lte_lan"`
	IPAliases              types.List   `tfsdk:"ip_aliases"`
	IPv6Aliases            types.List   `tfsdk:"ipv6_aliases"`
	ThirdPartyGateway      types.Bool   `tfsdk:"third_party_gateway"`
	NATOutboundIPAddresses types.List   `tfsdk:"nat_outbound_ip_addresses"`
	DHCPGuarding           types.Object `tfsdk:"dhcp_guarding"`
	DHCPServer             types.Object `tfsdk:"dhcp_server"`
	DHCPRelay              types.Object `tfsdk:"dhcp_relay"`

	// Data-source-only informational fields
	Purpose      types.String `tfsdk:"purpose"`
	Networkgroup types.String `tfsdk:"network_group"`

	// IPv6 detail fields (DS-only)
	IPv6StaticSubnet        types.String         `tfsdk:"ipv6_static_subnet"`
	IPv6PDInterface         types.String         `tfsdk:"ipv6_pd_interface"`
	IPv6PDPrefixid          types.String         `tfsdk:"ipv6_pd_prefixid"`
	IPv6PDStart             types.String         `tfsdk:"ipv6_pd_start"`
	IPv6PDStop              types.String         `tfsdk:"ipv6_pd_stop"`
	IPv6RA                  types.Bool           `tfsdk:"ipv6_ra"`
	IPv6RAPreferredLifetime timetypes.GoDuration `tfsdk:"ipv6_ra_preferred_lifetime"`
	IPv6RAPriority          types.String         `tfsdk:"ipv6_ra_priority"`
	IPv6RAValidLifetime     timetypes.GoDuration `tfsdk:"ipv6_ra_valid_lifetime"`

	// DHCPv6 server (DS-only)
	DHCPV6Server types.Object `tfsdk:"dhcp_v6_server"`

	// WAN fields (DS-only)
	WanDNS          types.List   `tfsdk:"wan_dns"`
	WanEgressQOS    types.Int64  `tfsdk:"wan_egress_qos"`
	WanGateway      types.String `tfsdk:"wan_gateway"`
	WanGatewayV6    types.String `tfsdk:"wan_gateway_v6"`
	WanIP           types.String `tfsdk:"wan_ip"`
	WanNetmask      types.String `tfsdk:"wan_netmask"`
	WanNetworkGroup types.String `tfsdk:"wan_network_group"`
	WanType         types.String `tfsdk:"wan_type"`
	WanTypeV6       types.String `tfsdk:"wan_type_v6"`
	WanUsername     types.String `tfsdk:"wan_username"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (d *networkDataSource) Metadata(
	ctx context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_network"
}

func (d *networkDataSource) Schema(
	ctx context.Context,
	req datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = datasource_network.NetworkDsDataSourceSchema(ctx)
	// Grafted rather than generated, as everywhere else: timeouts.Attributes
	// is a call, not a literal, so the code specification cannot carry it.
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(ctx)
}

func (d *networkDataSource) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	var config networkDataSourceModel
	diags := req.Config.Get(ctx, &config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	readTimeout, timeoutDiags := config.Timeouts.Read(ctx, 20*time.Minute)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	site := config.Site.ValueString()
	if site == "" {
		site = d.client.Site
	}

	var network *unifi.Network
	var err error

	if !config.ID.IsNull() && !config.ID.IsUnknown() {
		id := config.ID.ValueString()
		network, err = d.client.GetNetwork(ctx, site, id)
		if err != nil {
			if _, ok := err.(*unifi.NotFoundError); ok {
				resp.Diagnostics.AddError(
					"Network Not Found",
					fmt.Sprintf("Network with ID %s not found: %s", id, err),
				)
				return
			}
			resp.Diagnostics.AddError(
				"Error Reading Network",
				fmt.Sprintf("Could not read network with ID %s: %s", id, err),
			)
			return
		}
	} else if !config.Name.IsNull() && !config.Name.IsUnknown() {
		name := config.Name.ValueString()
		networks, err := d.client.ListNetwork(ctx, site)
		if err != nil {
			resp.Diagnostics.AddError("Error Reading Network", "Could not list networks: "+resourcekit.DiagErrorText(err))
			return
		}
		// LANs, WANs and VPNs share one collection, so the error names the purpose.
		network = lookupNamed(&resp.Diagnostics, networks, "Network", name,
			func(s *unifi.Network) *string { return s.Name },
			func(s *unifi.Network) string { return fmt.Sprintf("%s (%s)", s.ID, util.OrZero(s.Purpose)) })
		if network == nil {
			return
		}
	} else {
		resp.Diagnostics.AddError(
			"Missing Required Attribute",
			"Either 'id' or 'name' must be specified",
		)
		return
	}

	if err != nil {
		if _, ok := err.(*unifi.NotFoundError); ok {
			resp.Diagnostics.AddError(
				"Network Not Found",
				fmt.Sprintf("Network not found: %s", err),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Network",
			fmt.Sprintf("Could not read network: %s", err),
		)
		return
	}

	d.setDataSourceData(ctx, &resp.Diagnostics, network, &config, site)
	if resp.Diagnostics.HasError() {
		return
	}

	diags = resp.State.Set(ctx, config)
	resp.Diagnostics.Append(diags...)
}

func (d *networkDataSource) setDataSourceData(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *unifi.Network,
	model *networkDataSourceModel,
	site string,
) {
	model.ID = types.StringValue(network.ID)
	model.Site = types.StringValue(site)
	model.Name = types.StringPointerValue(network.Name)
	model.Purpose, model.ThirdPartyGateway = networkDataSourcePurposeFromNetwork(network)
	model.Networkgroup = types.StringPointerValue(network.NetworkGroup)

	// Shared with resource fields
	model.Enabled = types.BoolValue(network.Enabled)
	model.AutoScale = types.BoolValue(util.OrZero(network.AutoScaleEnabled))
	model.Subnet = types.StringPointerValue(network.IPSubnet)
	model.DomainName = types.StringPointerValue(network.DomainName)
	model.Vlan = types.Int64PointerValue(network.VLAN)
	model.NetworkIsolation = types.BoolValue(util.OrZero(network.NetworkIsolationEnabled))
	model.SettingPreference = types.StringPointerValue(network.SettingPreference)
	model.InternetAccess = types.BoolValue(network.InternetAccessEnabled == nil || *network.InternetAccessEnabled)
	model.IGMPSnooping = types.BoolValue(util.OrZero(network.IGMPSnooping))
	model.MulticastDNS = types.BoolValue(util.OrZero(network.MdnsEnabled)) //nolint:staticcheck // the only wire for a released attribute
	model.GatewayType = types.StringPointerValue(network.GatewayType)
	model.IPv6InterfaceType = types.StringPointerValue(network.IPV6InterfaceType)
	model.LteLAN = types.BoolValue(util.OrZero(network.LteLanEnabled))

	if len(network.IPAliases) > 0 {
		ipAliasesList, d := types.ListValueFrom(ctx, types.StringType, network.IPAliases)
		diags.Append(d...)
		model.IPAliases = ipAliasesList
	} else {
		model.IPAliases = types.ListNull(types.StringType)
	}

	// ipv6_aliases — not available in current API
	model.IPv6Aliases = types.ListNull(types.StringType)

	// nat_outbound_ip_addresses — not populated by API read
	model.NATOutboundIPAddresses = types.ListNull(
		types.ObjectType{AttrTypes: natOutboundIPAddresses()},
	)

	{
		dhcpGuardingValue := dhcpGuardingModel{
			Enabled: types.BoolValue(util.OrZero(network.DHCPguardEnabled)),
			Servers: networkDHCPGuardingServersFromNetwork(ctx, diags, network),
		}
		dhcpGuardingObj, d := types.ObjectValueFrom(
			ctx,
			dhcpGuardingValue.AttributeTypes(),
			dhcpGuardingValue,
		)
		diags.Append(d...)
		model.DHCPGuarding = dhcpGuardingObj
	}

	{
		dhcpBootObj := networkDataSourceBootFromNetwork(ctx, diags, network)
		dnsServersList := networkDHCPServerDNSFromNetwork(ctx, diags, network)
		winsObj := networkWINSFromNetwork(ctx, diags, network)

		dhcpServerValue := dhcpServerModel{
			Boot:              dhcpBootObj,
			Enabled:           types.BoolValue(util.OrZero(network.DHCPDEnabled)),
			Start:             types.StringPointerValue(network.DHCPDStart),
			Stop:              types.StringPointerValue(network.DHCPDStop),
			GatewayEnabled:    types.BoolValue(util.OrZero(network.DHCPDGatewayEnabled)),
			ConflictChecking:  types.BoolValue(util.OrZero(network.DHCPDConflictChecking)),
			NtpEnabled:        types.BoolValue(util.OrZero(network.DHCPDNtpEnabled)),
			TimeOffsetEnabled: types.BoolValue(util.OrZero(network.DHCPDTimeOffsetEnabled)),
			DnsEnabled:        types.BoolValue(util.OrZero(network.DHCPDDNSEnabled)),
			Leasetime:         util.DurationPtrValue(network.DHCPDLeaseTime, time.Second),
			Wins:              winsObj,
			WpadUrl:           strPtrOrNull(network.DHCPDWPAdUrl),
			TftpServer:        strPtrOrNull(network.DHCPDTFTPServer),
			UnifiController:   strPtrOrNull(network.DHCPDUnifiController),
			DnsServers:        dnsServersList,
			NtpServers:        networkNTPServersFromNetwork(ctx, diags, network),
		}
		dhcpServerObj, d := types.ObjectValueFrom(
			ctx,
			dhcpServerValue.AttributeTypes(),
			dhcpServerValue,
		)
		diags.Append(d...)
		model.DHCPServer = dhcpServerObj
	}

	{
		var relayServersVal types.List
		if len(network.DHCPRelayServers) > 0 {
			l, d := types.ListValueFrom(ctx, types.StringType, network.DHCPRelayServers)
			diags.Append(d...)
			relayServersVal = l
		} else {
			relayServersVal = types.ListNull(types.StringType)
		}
		dhcpRelayValue := dhcpRelayModel{
			Enabled: types.BoolValue(util.OrZero(network.DHCPRelayEnabled)),
			Servers: relayServersVal,
		}
		dhcpRelayObj, d := types.ObjectValueFrom(
			ctx,
			dhcpRelayValue.AttributeTypes(),
			dhcpRelayValue,
		)
		diags.Append(d...)
		model.DHCPRelay = dhcpRelayObj
	}

	// DS-only IPv6 fields
	model.IPv6StaticSubnet = types.StringPointerValue(network.IPV6Subnet)
	model.IPv6PDInterface = types.StringPointerValue(network.IPV6PDInterface)
	if util.OrZero(network.IPV6PDPrefixid) == "" {
		model.IPv6PDPrefixid = types.StringNull()
	} else {
		model.IPv6PDPrefixid = types.StringValue(util.OrZero(network.IPV6PDPrefixid))
	}
	model.IPv6PDStart = types.StringPointerValue(network.IPV6PDStart)
	model.IPv6PDStop = types.StringPointerValue(network.IPV6PDStop)
	model.IPv6RA = types.BoolValue(util.OrZero(network.IPV6RaEnabled))
	model.IPv6RAPreferredLifetime = util.DurationPtrValue(
		network.IPV6RaPreferredLifetime,
		time.Second,
	)
	model.IPv6RAPriority = types.StringPointerValue(network.IPV6RaPriority)
	model.IPv6RAValidLifetime = util.DurationPtrValue(network.IPV6RaValidLifetime, time.Second)

	{
		dhcpV6ServerValue := dhcpV6ServerModel{
			Enabled:    types.BoolValue(util.OrZero(network.DHCPDV6Enabled)),
			DNSAuto:    types.BoolValue(util.OrZero(network.DHCPDV6DNSAuto)),
			DNSServers: networkDHCPV6ServerDNSFromNetwork(ctx, diags, network),
			Lease:      types.Int64PointerValue(network.DHCPDV6LeaseTime),
			Start:      types.StringPointerValue(network.DHCPDV6Start),
			Stop:       types.StringPointerValue(network.DHCPDV6Stop),
		}
		dhcpV6ServerObj, d := types.ObjectValueFrom(
			ctx,
			dhcpV6ServerValue.AttributeTypes(),
			dhcpV6ServerValue,
		)
		diags.Append(d...)
		model.DHCPV6Server = dhcpV6ServerObj
	}

	model.WanDNS = networkDataSourceWANDNSFromNetwork(ctx, diags, network)

	model.WanEgressQOS = types.Int64PointerValue(network.WANEgressQOS)
	model.WanGateway = types.StringPointerValue(network.WANGateway)
	if util.OrZero(network.WANGatewayV6) == "" {
		model.WanGatewayV6 = types.StringNull()
	} else {
		model.WanGatewayV6 = types.StringValue(util.OrZero(network.WANGatewayV6))
	}
	model.WanIP = types.StringPointerValue(network.WANIP)
	model.WanNetmask = types.StringPointerValue(network.WANNetmask)
	model.WanNetworkGroup = types.StringPointerValue(network.WANNetworkGroup)
	model.WanType = types.StringPointerValue(network.WANType)
	model.WanTypeV6 = types.StringPointerValue(network.WANTypeV6)
	if util.OrZero(network.WANUsername) == "" {
		model.WanUsername = types.StringNull()
	} else {
		model.WanUsername = types.StringValue(util.OrZero(network.WANUsername))
	}
}

// collectNonEmptyStrings returns a slice of non-empty strings from the provided values.
func collectNonEmptyStrings(vals ...string) []string {
	var result []string
	for _, v := range vals {
		if v != "" {
			result = append(result, v)
		}
	}
	return result
}

// collectNonEmptyStringPointers returns a slice of non-nil, non-empty strings from the provided pointers.
func collectNonEmptyStringPointers(ptrs ...*string) []string {
	var result []string
	for _, p := range ptrs {
		if p != nil && *p != "" {
			result = append(result, *p)
		}
	}
	return result
}

// Each function below is the read half of a per-Terraform-member mapping this
// data source's fact-coverage policy names by function; being read-only, there's no to_api half.

// stringListOrNull renders collected addresses as a list, or null when there
// are none -- every collection below ends this way, since a sparse none-set means absent, not an empty list.
func stringListOrNull(
	ctx context.Context,
	diags *diag.Diagnostics,
	values []string,
) types.List {
	if len(values) == 0 {
		return types.ListNull(types.StringType)
	}
	list, d := types.ListValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	return list
}

// networkDataSourcePurposeFromNetwork reads purpose and third_party_gateway from
// the one observed purpose field: third_party_gateway is whether that value is vlan-only.
func networkDataSourcePurposeFromNetwork(network *unifi.Network) (types.String, types.Bool) {
	return types.StringValue(util.OrZero(network.Purpose)),
		types.BoolValue(util.OrZero(network.Purpose) == unifi.PurposeVLANOnly)
}

// networkDataSourceBootFromNetwork reads dhcp_server.boot, which groups three
// flat observed fields the wire keeps apart.
func networkDataSourceBootFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *unifi.Network,
) types.Object {
	filename := types.StringNull()
	if network.DHCPDBootFilename != nil && *network.DHCPDBootFilename != "" {
		filename = types.StringValue(*network.DHCPDBootFilename)
	}
	value := dhcpBootModel{
		Enabled:  types.BoolValue(util.OrZero(network.DHCPDBootEnabled)),
		Server:   types.StringValue(util.OrZero(network.DHCPDBootServer)),
		Filename: filename,
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	diags.Append(d...)
	return object
}

// networkDataSourceWANDNSFromNetwork collects wan_dns from four observed slots
// (first two pointers, last two strings), the pointer pair first so order is by slot, not representation.
func networkDataSourceWANDNSFromNetwork(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *unifi.Network,
) types.List {
	servers := collectNonEmptyStringPointers(network.WANDNS1, network.WANDNS2)
	servers = append(servers, collectNonEmptyStrings(util.OrZero(network.WANDNS3), util.OrZero(network.WANDNS4))...)
	return stringListOrNull(ctx, diags, servers)
}
