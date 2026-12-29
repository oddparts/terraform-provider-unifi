package unifi

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// How unifi_network's attributes that cover several members of the wire, or
// share one, are written and read.

type (
	networkChange   = resourcekit.Change[netModel]
	networkReceived = resourcekit.Received[netModel]
)

func networkWritePurpose(_ context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	purpose := c.Next.Purpose.ValueString()
	if purpose == "" {
		purpose = ui.PurposeCorporate
	}
	if c.Next.ThirdPartyGateway.ValueBool() {
		purpose = ui.PurposeVLANOnly
	}
	p.Purpose = ui.Set(purpose)
	// networkgroup is not modelled and the controller requires it.
	p.NetworkGroup = ui.Set("LAN")
	return nil
}

func networkReadPurpose(_ context.Context, sdk *ui.Network, in networkReceived, model *netModel) diag.Diagnostics {
	model.Purpose, model.ThirdPartyGateway = networkPurposeFromNetwork(sdk)
	if util.OrZero(sdk.Purpose) == ui.PurposeVLANOnly {
		if in.Imported {
			in.Known.SettingPreference = types.StringUnknown()
		}
		networkPreserveVLANOnly(model, in.Known, sdk)
	}
	return nil
}

func networkWriteMulticastDNS(_ context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	p.MdnsEnabled = ui.Set(c.Next.MulticastDNS.ValueBool())
	return nil
}

// Some controllers force mdns_enabled off on a corporate network, so a value
// already known stands.
func networkReadMulticastDNS(_ context.Context, sdk *ui.Network, in networkReceived, model *netModel) diag.Diagnostics {
	model.MulticastDNS = in.Known.MulticastDNS
	if model.MulticastDNS.IsNull() || model.MulticastDNS.IsUnknown() {
		model.MulticastDNS = types.BoolValue(util.OrZero(sdk.MdnsEnabled)) //nolint:staticcheck // the only wire for a released attribute
	}
	return nil
}

func networkWriteVLAN(_ context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	vlan := c.Next.VLAN
	if vlan.IsNull() && c.Prior != nil {
		// The controller refuses to take the VLAN off a network, so a removal is
		// reported instead of failing the whole update.
		vlan = c.Prior.VLAN
	}
	tagged := !vlan.IsNull() && !vlan.IsUnknown()
	if tagged {
		p.VLAN = ui.Set(vlan.ValueInt64())
	}
	p.VLANEnabled = ui.Set(tagged)
	return nil
}

func networkReadVLAN(_ context.Context, sdk *ui.Network, _ networkReceived, model *netModel) diag.Diagnostics {
	model.VLAN = types.Int64PointerValue(sdk.VLAN)
	return nil
}

// networkBlock is a nested object before and after a change. ok is false when
// the plan leaves the block to the controller.
func networkBlock[T any](
	ctx context.Context, c networkChange, block func(*netModel) types.Object,
) (now, was T, ok bool, diags diag.Diagnostics) {
	planned := block(c.Plan)
	if planned.IsNull() || planned.IsUnknown() {
		return now, was, false, nil
	}
	diags.Append(block(c.Next).As(ctx, &now, basetypes.ObjectAsOptions{})...)
	if c.Prior != nil {
		if prior := block(c.Prior); !prior.IsNull() && !prior.IsUnknown() {
			diags.Append(prior.As(ctx, &was, basetypes.ObjectAsOptions{})...)
		}
	}
	return now, was, !diags.HasError(), diags
}

func networkStrings(ctx context.Context, diags *diag.Diagnostics, list types.List) []string {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var values []string
	diags.Append(list.ElementsAs(ctx, &values, false)...)
	return values
}

// fillSlots writes values into numbered members, and "" into the unused ones
// among the first used.
func fillSlots(values []string, used int, slots ...*ui.Opt[string]) {
	for i, slot := range slots {
		switch {
		case i < len(values):
			*slot = ui.Set(values[i])
		case i < used:
			*slot = ui.Set("")
		}
	}
}

// setText writes a value unless it is empty.
func setText(to *ui.Opt[string], now types.String) {
	if now.ValueString() != "" {
		*to = ui.Set(now.ValueString())
	}
}

// setOrClearText writes "" as well, over a stored value.
func setOrClearText(to *ui.Opt[string], now, was types.String) {
	if now.ValueString() != "" || was.ValueString() != "" {
		*to = ui.Set(now.ValueString())
	}
}

func networkWriteGuarding(ctx context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	now, was, ok, diags := networkBlock[dhcpGuardingModel](ctx, c, func(m *netModel) types.Object { return m.DHCPGuarding })
	if !ok {
		return diags
	}
	p.DHCPguardEnabled = ui.Set(now.Enabled.ValueBool())
	// The controller refuses an empty first slot, so the last server stays.
	if servers := networkStrings(ctx, &diags, now.Servers); len(servers) > 0 {
		fillSlots(servers, len(was.Servers.Elements()), &p.DHCPDIP1, &p.DHCPDIP2, &p.DHCPDIP3)
	}
	return diags
}

func networkReadGuarding(ctx context.Context, sdk *ui.Network, _ networkReceived, model *netModel) diag.Diagnostics {
	var diags diag.Diagnostics
	model.DHCPGuarding = networkObject(ctx, &diags, dhcpGuardingModel{
		Enabled: types.BoolValue(util.OrZero(sdk.DHCPguardEnabled)),
		Servers: networkDHCPGuardingServersFromNetwork(ctx, &diags, sdk),
	})
	return diags
}

func networkWriteDHCPServer(ctx context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	now, was, ok, diags := networkBlock[dhcpServerModel](ctx, c, func(m *netModel) types.Object { return m.DHCPServer })
	if !ok {
		return diags
	}
	p.DHCPDEnabled = ui.Set(now.Enabled.ValueBool())
	p.DHCPDGatewayEnabled = ui.Set(now.GatewayEnabled.ValueBool())
	p.DHCPDConflictChecking = ui.Set(now.ConflictChecking.ValueBool())
	p.DHCPDNtpEnabled = ui.Set(now.NtpEnabled.ValueBool())
	p.DHCPDTimeOffsetEnabled = ui.Set(now.TimeOffsetEnabled.ValueBool())
	p.DHCPDDNSEnabled = ui.Set(now.DnsEnabled.ValueBool())
	setText(&p.DHCPDStart, now.Start)
	setText(&p.DHCPDStop, now.Stop)
	if seconds := util.DurationUnitsPtr(now.Leasetime, time.Second); seconds != nil {
		p.DHCPDLeaseTime = ui.Set(*seconds)
	}
	setOrClearText(&p.DHCPDWPAdUrl, now.WpadUrl, was.WpadUrl)
	setOrClearText(&p.DHCPDTFTPServer, now.TftpServer, was.TftpServer)
	setOrClearText(&p.DHCPDUnifiController, now.UnifiController, was.UnifiController)
	fillSlots(networkStrings(ctx, &diags, now.DnsServers), 4,
		&p.DHCPDDNS1, &p.DHCPDDNS2, &p.DHCPDDNS3, &p.DHCPDDNS4)
	// The controller refuses an empty first NTP server where one is stored, so
	// a removed list is reported instead.
	if !now.NtpServers.IsNull() || len(was.NtpServers.Elements()) == 0 {
		fillSlots(networkStrings(ctx, &diags, now.NtpServers), 2, &p.DHCPDNtp1, &p.DHCPDNtp2)
	}

	var boot dhcpBootModel
	if !now.Boot.IsNull() && !now.Boot.IsUnknown() {
		diags.Append(now.Boot.As(ctx, &boot, basetypes.ObjectAsOptions{})...)
	}
	p.DHCPDBootEnabled = ui.Set(boot.Enabled.ValueBool())
	setText(&p.DHCPDBootServer, boot.Server)
	setText(&p.DHCPDBootFilename, boot.Filename)

	var wins winsModel
	if !now.Wins.IsNull() && !now.Wins.IsUnknown() {
		diags.Append(now.Wins.As(ctx, &wins, basetypes.ObjectAsOptions{})...)
	}
	p.DHCPDWinsEnabled = ui.Set(wins.Enabled.ValueBool())
	fillSlots(networkStrings(ctx, &diags, wins.Addresses), 2, &p.DHCPDWins1, &p.DHCPDWins2)
	return diags
}

func networkReadDHCPServer(ctx context.Context, sdk *ui.Network, _ networkReceived, model *netModel) diag.Diagnostics {
	var diags diag.Diagnostics
	model.DHCPServer = networkObject(ctx, &diags, dhcpServerModel{
		Boot:              networkBootFromNetwork(ctx, &diags, sdk),
		Enabled:           types.BoolValue(util.OrZero(sdk.DHCPDEnabled)),
		GatewayEnabled:    types.BoolValue(util.OrZero(sdk.DHCPDGatewayEnabled)),
		ConflictChecking:  types.BoolValue(util.OrZero(sdk.DHCPDConflictChecking)),
		NtpEnabled:        types.BoolValue(util.OrZero(sdk.DHCPDNtpEnabled)),
		TimeOffsetEnabled: types.BoolValue(util.OrZero(sdk.DHCPDTimeOffsetEnabled)),
		DnsEnabled:        types.BoolValue(util.OrZero(sdk.DHCPDDNSEnabled)),
		Leasetime:         util.DurationPtrValue(sdk.DHCPDLeaseTime, time.Second),
		Wins:              networkWINSFromNetwork(ctx, &diags, sdk),
		WpadUrl:           strPtrOrNull(sdk.DHCPDWPAdUrl),
		Start:             types.StringPointerValue(sdk.DHCPDStart),
		Stop:              types.StringPointerValue(sdk.DHCPDStop),
		TftpServer:        strPtrOrNull(sdk.DHCPDTFTPServer),
		UnifiController:   strPtrOrNull(sdk.DHCPDUnifiController),
		DnsServers:        networkDHCPServerDNSFromNetwork(ctx, &diags, sdk),
		NtpServers:        networkNTPServersFromNetwork(ctx, &diags, sdk),
	})
	return diags
}

func networkWriteDHCPV6Server(ctx context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	now, was, ok, diags := networkBlock[dhcpV6ServerModel](ctx, c, func(m *netModel) types.Object { return m.DHCPV6Server })
	if !ok {
		return diags
	}
	p.DHCPDV6Enabled = ui.Set(now.Enabled.ValueBool())
	p.DHCPDV6DNSAuto = ui.Set(now.DNSAuto.ValueBool())
	setText(&p.DHCPDV6Start, now.Start)
	setText(&p.DHCPDV6Stop, now.Stop)
	if !now.Lease.IsUnknown() && (!now.Lease.IsNull() || was.Lease.ValueInt64() != 0) {
		p.DHCPDV6LeaseTime = ui.Set(now.Lease.ValueInt64())
	}
	fillSlots(networkStrings(ctx, &diags, now.DNSServers), len(was.DNSServers.Elements()),
		&p.DHCPDV6DNS1, &p.DHCPDV6DNS2, &p.DHCPDV6DNS3, &p.DHCPDV6DNS4)
	return diags
}

func networkReadDHCPV6Server(ctx context.Context, sdk *ui.Network, _ networkReceived, model *netModel) diag.Diagnostics {
	var diags diag.Diagnostics
	model.DHCPV6Server = networkObject(ctx, &diags, dhcpV6ServerModel{
		Enabled:    types.BoolValue(util.OrZero(sdk.DHCPDV6Enabled)),
		DNSAuto:    types.BoolValue(util.OrZero(sdk.DHCPDV6DNSAuto)),
		DNSServers: networkDHCPV6ServerDNSFromNetwork(ctx, &diags, sdk),
		Lease:      types.Int64PointerValue(sdk.DHCPDV6LeaseTime),
		Start:      types.StringPointerValue(sdk.DHCPDV6Start),
		Stop:       types.StringPointerValue(sdk.DHCPDV6Stop),
	})
	return diags
}

func networkWriteRelay(ctx context.Context, c networkChange, p *ui.LANPatch) diag.Diagnostics {
	now, was, ok, diags := networkBlock[dhcpRelayModel](ctx, c, func(m *netModel) types.Object { return m.DHCPRelay })
	if !ok {
		return diags
	}
	p.DHCPRelayEnabled = ui.Set(now.Enabled.ValueBool())
	if !now.Servers.IsUnknown() && (!now.Servers.IsNull() || len(was.Servers.Elements()) > 0) {
		p.DHCPRelayServers = ui.SetSlice(networkStrings(ctx, &diags, now.Servers))
	}
	return diags
}

func networkReadRelay(ctx context.Context, sdk *ui.Network, _ networkReceived, model *netModel) diag.Diagnostics {
	var diags diag.Diagnostics
	model.DHCPRelay = networkObject(ctx, &diags, dhcpRelayModel{
		Enabled: types.BoolValue(util.OrZero(sdk.DHCPRelayEnabled)),
		Servers: stringListOrNull(ctx, &diags, sdk.DHCPRelayServers),
	})
	return diags
}

func networkObject(
	ctx context.Context, diags *diag.Diagnostics, block interface{ AttributeTypes() map[string]attr.Type },
) types.Object {
	object, d := types.ObjectValueFrom(ctx, block.AttributeTypes(), block)
	diags.Append(d...)
	return object
}
