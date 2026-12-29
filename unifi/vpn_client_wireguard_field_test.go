package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// The controller echoes back whatever private key and preshared key it
// holds -- Encode sent them, so Decode sees them on network -- regardless of
// how the practitioner supplied them. A null prior attribute is the only
// signal that adopting the echo isn't safe.
func TestDecodeVPNClientWireguardNeverLeaksAWriteOnlyKeyBackIntoState(t *testing.T) {
	ctx := context.Background()
	echoedKey := "must-not-enter-state-key"
	echoedPSK := "must-not-enter-state-psk"
	network := &ui.Network{
		WireguardPrivateKey:                &echoedKey,
		WireguardClientPresharedKeyEnabled: new(true),
		WireguardClientPresharedKey:        &echoedPSK,
	}

	writeOnlyPrior := wireguardModel{
		PrivateKey:          types.StringNull(),
		PrivateKeyWO:        types.StringNull(),
		PrivateKeyWOVersion: types.Int64Value(7),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(false),
		PresharedKey:        types.StringNull(),
		Interface:           types.StringValue("wan"),
		DnsServers:          types.ListNull(types.StringType),
	}
	writeOnlyPriorObject, d := types.ObjectValueFrom(ctx, writeOnlyPrior.AttributeTypes(), writeOnlyPrior)
	if d.HasError() {
		t.Fatalf("building the prior object: %v", d)
	}

	object, diags := decodeVPNClientWireguard(ctx, network, writeOnlyPriorObject, false)
	if diags.HasError() {
		t.Fatalf("Decode: %v", diags)
	}
	var got wireguardModel
	if d := object.As(ctx, &got, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("reading back the decoded object: %v", d)
	}
	if !got.PrivateKey.IsNull() || !got.PresharedKey.IsNull() || !got.PrivateKeyWO.IsNull() {
		t.Error("a key the configuration does not store entered state")
	}
	// private_key_wo_version has no wire, so a refresh can only get it from prior.
	if got.PrivateKeyWOVersion.ValueInt64() != 7 {
		t.Errorf("private_key_wo_version = %d, want 7 carried forward from prior state",
			got.PrivateKeyWOVersion.ValueInt64())
	}
}

// TestDecodeVPNClientWireguardKeepsRoundTrippingAConfigManagedKey is the
// control for the test above: a practitioner using plain private_key (prior
// non-null) must keep seeing the controller's echo, or the write-only guard
// is silently nulling every apply rather than only the write-only ones.
func TestDecodeVPNClientWireguardKeepsRoundTrippingAConfigManagedKey(t *testing.T) {
	ctx := context.Background()
	echoed := "privkey"
	network := &ui.Network{WireguardPrivateKey: &echoed}

	prior := wireguardModel{
		PrivateKey:          types.StringValue("privkey"),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(false),
		PresharedKey:        types.StringNull(),
		Interface:           types.StringValue("wan"),
		DnsServers:          types.ListNull(types.StringType),
	}
	priorObject, d := types.ObjectValueFrom(ctx, prior.AttributeTypes(), prior)
	if d.HasError() {
		t.Fatalf("building the prior object: %v", d)
	}

	object, diags := decodeVPNClientWireguard(ctx, network, priorObject, false)
	if diags.HasError() {
		t.Fatalf("Decode: %v", diags)
	}
	var got wireguardModel
	if d := object.As(ctx, &got, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("reading back the decoded object: %v", d)
	}
	if got.PrivateKey.ValueString() != "privkey" {
		t.Errorf("private_key = %q, want %q; a config-managed key must keep round-tripping",
			got.PrivateKey.ValueString(), "privkey")
	}
}

// TestDecodeVPNClientWireguardKeepsRoundTrippingAConfigManagedPresharedKey is
// preshared_key's sibling of the control above: a prior with a non-null
// preshared_key must adopt the controller's echo, not keep the prior value.
// The two differ on purpose -- a decode that kept the prior instead of
// adopting the echo would still pass a same-value assertion.
func TestDecodeVPNClientWireguardKeepsRoundTrippingAConfigManagedPresharedKey(t *testing.T) {
	ctx := context.Background()
	echoedFromController := "psk-from-controller"
	network := &ui.Network{
		WireguardClientPresharedKeyEnabled: new(true),
		WireguardClientPresharedKey:        &echoedFromController,
	}

	prior := wireguardModel{
		PrivateKey:          types.StringNull(),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(true),
		PresharedKey:        types.StringValue("psk-from-prior-state"),
		Interface:           types.StringValue("wan"),
		DnsServers:          types.ListNull(types.StringType),
	}
	priorObject, d := types.ObjectValueFrom(ctx, prior.AttributeTypes(), prior)
	if d.HasError() {
		t.Fatalf("building the prior object: %v", d)
	}

	object, diags := decodeVPNClientWireguard(ctx, network, priorObject, false)
	if diags.HasError() {
		t.Fatalf("Decode: %v", diags)
	}
	var got wireguardModel
	if d := object.As(ctx, &got, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("reading back the decoded object: %v", d)
	}
	if got.PresharedKey.ValueString() != echoedFromController {
		t.Errorf("preshared_key = %q, want %q; the controller's echo must win over the prior value",
			got.PresharedKey.ValueString(), echoedFromController)
	}
}

// vpnClientWireguardBlockWithServers builds a wireguard block with
// dns_servers set to exactly the given list. SizeBetween(1,2) means a real
// config can never send an empty list here, so unlike vpn_server's DNS
// block this builder never takes one.
func vpnClientWireguardBlockWithServers(t *testing.T, servers []string) types.Object {
	t.Helper()
	ctx := context.Background()
	list, d := types.ListValueFrom(ctx, types.StringType, servers)
	if d.HasError() {
		t.Fatalf("building dns_servers list: %v", d)
	}
	value := wireguardModel{
		PrivateKey:          types.StringValue("WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="),
		PrivateKeyWO:        types.StringNull(),
		PrivateKeyWOVersion: types.Int64Null(),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(false),
		PresharedKey:        types.StringNull(),
		Interface:           types.StringNull(),
		DnsServers:          list,
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	if d.HasError() {
		t.Fatalf("building wireguard object: %v", d)
	}
	return object
}

// vpnClientWireguardBlockServersOmitted describes a wireguard block that is
// part of the apply (a private key is set) but doesn't mention dns_servers
// at all.
func vpnClientWireguardBlockServersOmitted(t *testing.T) types.Object {
	t.Helper()
	value := wireguardModel{
		PrivateKey:          types.StringValue("WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="),
		PrivateKeyWO:        types.StringNull(),
		PrivateKeyWOVersion: types.Int64Null(),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(false),
		PresharedKey:        types.StringNull(),
		Interface:           types.StringNull(),
		DnsServers:          types.ListNull(types.StringType),
	}
	object, d := types.ObjectValueFrom(context.Background(), value.AttributeTypes(), value)
	if d.HasError() {
		t.Fatalf("building wireguard object: %v", d)
	}
	return object
}

// A shorter list clears the slot it no longer reaches, and an absent list
// leaves both alone: the controller refuses an empty first server.
func TestVPNClientDNSAcrossPriorAndPlanShapes(t *testing.T) {
	with := func(servers ...string) *vpnClientKitModel {
		return &vpnClientKitModel{Wireguard: vpnClientWireguardBlockWithServers(t, servers)}
	}
	for name, test := range map[string]struct {
		prior, plan *vpnClientKitModel
		want        [2]any
	}{
		"one of two dropped": {with("1.1.1.1", "2.2.2.2"), with("9.9.9.9"), [2]any{"9.9.9.9", ""}},
		"list removed": {
			with("1.1.1.1", "2.2.2.2"),
			&vpnClientKitModel{Wireguard: vpnClientWireguardBlockServersOmitted(t)},
			[2]any{nil, nil},
		},
		"one added": {with("1.1.1.1"), with("1.1.1.1", "2.2.2.2"), [2]any{"1.1.1.1", "2.2.2.2"}},
		"no block before": {
			&vpnClientKitModel{Wireguard: types.ObjectNull(wireguardModel{}.AttributeTypes())},
			with("1.1.1.1"),
			[2]any{"1.1.1.1", nil},
		},
	} {
		body, diags := vpnClientKitSpec().PatchBody(t.Context(), test.plan, test.prior)
		if diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}
		if got := [2]any{body["dhcpd_dns_1"], body["dhcpd_dns_2"]}; got != test.want {
			t.Errorf("%s: sent %v, want %v", name, got, test.want)
		}
	}
}
