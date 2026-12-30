package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// vpnClientWriteWireguard writes what the block gives and leaves out the rest:
// the controller refuses an empty peer, key or first DNS server, so none of
// them can be cleared.
func vpnClientWriteWireguard(
	ctx context.Context, c resourcekit.Change[vpnClientKitModel], p *ui.VPNClientPatch,
) diag.Diagnostics {
	var network ui.Network
	diags := encodeVPNClientWireguard(ctx, c.Next.Wireguard, &network)
	if key, ok := c.Config.Wireguard.Attributes()["private_key_wo"].(types.String); ok && key.ValueString() != "" {
		if rotates, version, d := vpnClientRotatesKey(ctx, c); d.HasError() || rotates {
			diags.Append(d...)
			network.WireguardPrivateKey = key.ValueStringPointer()
		} else {
			network.WireguardPrivateKey = nil // nor a file's, which it stands in for
			diags.Append(resourcekit.UnsentWriteOnly("wireguard.private_key", version)...)
		}
	}
	if c.Prior != nil && !c.Prior.Wireguard.IsNull() && network.DHCPDDNS1 != nil && network.DHCPDDNS2 == nil {
		var before ui.Network
		diags.Append(encodeVPNClientWireguard(ctx, c.Prior.Wireguard, &before)...)
		if before.DHCPDDNS2 != nil {
			network.DHCPDDNS2 = util.Ptr("")
		}
	}
	if diags.HasError() {
		return diags
	}
	p.WireguardClientPresharedKeyEnabled = ui.Set(util.OrZero(network.WireguardClientPresharedKeyEnabled))
	setPresent(&p.WireguardPrivateKey, network.WireguardPrivateKey)
	setPresent(&p.WireguardInterface, network.WireguardInterface)
	setPresent(&p.WireguardClientPresharedKey, network.WireguardClientPresharedKey)
	setPresent(&p.WireguardClientMode, network.WireguardClientMode)
	setPresent(&p.WireguardClientPeerPublicKey, network.WireguardClientPeerPublicKey)
	setPresent(&p.WireguardClientPeerIP, network.WireguardClientPeerIP)
	setPresent(&p.WireguardClientPeerPort, network.WireguardClientPeerPort)
	setPresent(&p.DHCPDDNS1, network.DHCPDDNS1)
	setPresent(&p.DHCPDDNS2, network.DHCPDDNS2)
	return diags
}

// vpnClientRotatesKey is resourcekit.RotatesWriteOnly for a tunnel, whose key
// can also have come from its configuration file.
func vpnClientRotatesKey(
	ctx context.Context, c resourcekit.Change[vpnClientKitModel],
) (rotates bool, version types.Int64, diags diag.Diagnostics) {
	var now, was wireguardModel
	diags = c.Next.Wireguard.As(ctx, &now, basetypes.ObjectAsOptions{})
	if c.Prior == nil || c.Prior.Wireguard.IsNull() {
		return true, now.PrivateKeyWOVersion, diags
	}
	diags.Append(c.Prior.Wireguard.As(ctx, &was, basetypes.ObjectAsOptions{})...)
	return resourcekit.RotatesWriteOnly(now.PrivateKey, was.PrivateKey, now.PrivateKeyWOVersion, was.PrivateKeyWOVersion) ||
		now.Configuration.IsNull() && !was.Configuration.IsNull(), now.PrivateKeyWOVersion, diags
}

// setPresent sets a patch member from an optional value.
func setPresent[T any](member *ui.Opt[T], value *T) {
	if value != nil {
		*member = ui.Set(*value)
	}
}

// vpnClientReadWireguard reads the block back. The controller reports a peer
// even for a tunnel described by a file, so a known file stands in for it.
func vpnClientReadWireguard(
	ctx context.Context, sdk *ui.Network, in resourcekit.Received[vpnClientKitModel], m *vpnClientKitModel,
) diag.Diagnostics {
	object, diags := decodeVPNClientWireguard(ctx, sdk, in.Known.Wireguard, in.Imported)
	m.Wireguard = object
	known := in.Known.Wireguard
	if diags.HasError() || known.IsNull() || known.IsUnknown() {
		return diags
	}
	var before, after wireguardModel
	diags.Append(known.As(ctx, &before, basetypes.ObjectAsOptions{})...)
	diags.Append(object.As(ctx, &after, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || before.Configuration.IsNull() || before.Configuration.IsUnknown() {
		return diags
	}
	after.Configuration = before.Configuration
	after.Peer = types.ObjectNull(wireguardPeerModel{}.AttributeTypes())
	// What the file supplied is not in the block, so neither is it here.
	after.DnsServers = before.DnsServers
	after.PrivateKey = before.PrivateKey
	after.PresharedKey = before.PresharedKey
	after.PresharedKeyEnabled = before.PresharedKeyEnabled
	object, d := types.ObjectValueFrom(ctx, after.AttributeTypes(), after)
	diags.Append(d...)
	m.Wireguard = object
	return diags
}

func encodeVPNClientWireguard(
	ctx context.Context,
	object types.Object,
	network *ui.Network,
) diag.Diagnostics {
	var diags diag.Diagnostics
	var wireguard wireguardModel
	diags.Append(object.As(ctx, &wireguard, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return diags
	}

	network.WireguardPrivateKey = wireguard.PrivateKey.ValueStringPointer()
	network.WireguardClientPresharedKeyEnabled = new(wireguard.PresharedKeyEnabled.ValueBool())
	network.WireguardInterface = wireguard.Interface.ValueStringPointer()

	if !wireguard.DnsServers.IsNull() && !wireguard.DnsServers.IsUnknown() {
		var dnsServers []string
		diags.Append(wireguard.DnsServers.ElementsAs(ctx, &dnsServers, false)...)
		if diags.HasError() {
			return diags
		}
		wireguardDNSServersToNetwork(dnsServers, network)
	}

	switch {
	case !wireguard.Configuration.IsNull() && !wireguard.Configuration.IsUnknown():
		var config wireguardConfigurationModel
		diags.Append(wireguard.Configuration.As(ctx, &config, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return diags
		}
		parsed, err := parseWireGuardBase64Config(config.Content.ValueString())
		if err != nil {
			diags.AddError("Invalid WireGuard Configuration File",
				"Failed to parse WireGuard configuration: "+resourcekit.DiagErrorText(err))
			return diags
		}
		network.WireguardClientMode = util.Ptr("manual")
		network.WireguardClientPeerPublicKey = util.Ptr(parsed.PublicKey)
		network.WireguardClientPeerIP = util.Ptr(parsed.EndpointIP)
		network.WireguardClientPeerPort = util.Ptr(parsed.EndpointPort)
		if parsed.PrivateKey != "" &&
			(wireguard.PrivateKey.IsNull() || wireguard.PrivateKey.IsUnknown()) {
			network.WireguardPrivateKey = util.Ptr(parsed.PrivateKey)
		}
		if parsed.PresharedKey != "" {
			network.WireguardClientPresharedKeyEnabled = new(true)
			network.WireguardClientPresharedKey = util.Ptr(parsed.PresharedKey)
		}
		if len(parsed.DNS) > 0 && wireguard.DnsServers.IsNull() {
			wireguardDNSServersToNetwork(parsed.DNS, network)
		}
	case !wireguard.Peer.IsNull() && !wireguard.Peer.IsUnknown():
		var peer wireguardPeerModel
		diags.Append(wireguard.Peer.As(ctx, &peer, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return diags
		}
		// The mode goes with the peer: wireguardPeerToNetwork writes it.
		wireguardPeerToNetwork(peer, network)
	}

	if wireguard.PresharedKeyEnabled.ValueBool() && !wireguard.PresharedKey.IsNull() {
		network.WireguardClientPresharedKey = wireguard.PresharedKey.ValueStringPointer()
	}
	return diags
}

// decodeVPNClientPeer builds the peer block from what the controller reports,
// and returns null when it reports no manual mode.
//
// The controller always reports manual mode, even for a config file
// converted to it on the way out, so this alone can't tell a peer config from
// a file config -- only prior state (vpnClientReadWireguard) can, and it
// overrides this answer for the file case.
func decodeVPNClientPeer(
	ctx context.Context,
	diags *diag.Diagnostics,
	network *ui.Network,
) types.Object {
	if network.WireguardClientMode == nil || *network.WireguardClientMode != "manual" {
		return types.ObjectNull(wireguardPeerModel{}.AttributeTypes())
	}
	return wireguardPeerFromNetwork(ctx, diags, network)
}

// decodeVPNClientWireguard reads the keys only into attributes that already
// hold one: a null private_key means the key came from private_key_wo or a
// file, and reading it would put it in state. An import knows neither, so it
// takes what the controller returns.
//
// private_key_wo_version is on no wire, so only prior has it.
func decodeVPNClientWireguard(
	ctx context.Context,
	network *ui.Network,
	prior types.Object,
	imported bool,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	privateKey := types.StringNull()
	presharedKey := types.StringNull()
	version := types.Int64Null()
	if !prior.IsNull() && !prior.IsUnknown() {
		var before wireguardModel
		diags.Append(prior.As(ctx, &before, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return types.ObjectNull(wireguardModel{}.AttributeTypes()), diags
		}
		if !before.PrivateKey.IsNull() {
			privateKey = types.StringPointerValue(network.WireguardPrivateKey)
		}
		if !before.PresharedKey.IsNull() {
			presharedKey = types.StringPointerValue(network.WireguardClientPresharedKey)
		}
		version = before.PrivateKeyWOVersion
	}
	if imported {
		if key := network.WireguardPrivateKey; key != nil && *key != "" {
			privateKey = types.StringValue(*key)
		}
		if key := network.WireguardClientPresharedKey; util.OrZero(network.WireguardClientPresharedKeyEnabled) && key != nil && *key != "" {
			presharedKey = types.StringValue(*key)
		}
	}

	value := wireguardModel{
		PrivateKey: privateKey,
		// Never read back, whatever the controller echoes: write-only means
		// write-only.
		PrivateKeyWO:        types.StringNull(),
		PrivateKeyWOVersion: version,
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                decodeVPNClientPeer(ctx, &diags, network),
		PresharedKeyEnabled: types.BoolValue(util.OrZero(network.WireguardClientPresharedKeyEnabled)),
		PresharedKey:        presharedKey,
		Interface:           types.StringPointerValue(network.WireguardInterface),
		DnsServers:          wireguardDNSServersFromNetwork(ctx, &diags, network),
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	diags.Append(d...)
	return object, diags
}
