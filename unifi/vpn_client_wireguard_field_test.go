package unifi

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// derefOrEmpty reads a possibly-nil DHCPDDNS slot for comparison and
// printing, nil reading as "" -- the slots are *string as of go-unifi
// v1.109.0.
func derefOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func wireguardSpec(wires []string) resourcekit.Spec[vpnClientKitModel, ui.Network] {
	field := vpnClientWireguardField()
	field.Wires = wires
	return resourcekit.Spec[vpnClientKitModel, ui.Network]{
		TypeName: "unifi_vpn_client",
		Fields:   []resourcekit.Field[vpnClientKitModel, ui.Network]{field},
	}
}

func wireguardPlan(t *testing.T) *vpnClientKitModel {
	t.Helper()
	dns, diags := types.ListValueFrom(context.Background(), types.StringType,
		[]string{"10.0.0.1", "10.0.0.2"})
	if diags.HasError() {
		t.Fatal(diags)
	}
	value := wireguardModel{
		PrivateKey:          types.StringValue("privkey"),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(false),
		PresharedKey:        types.StringNull(),
		Interface:           types.StringValue("wan"),
		DnsServers:          dns,
	}
	object, d := types.ObjectValueFrom(context.Background(), value.AttributeTypes(), value)
	if d.HasError() {
		t.Fatal(d)
	}
	return &vpnClientKitModel{Wireguard: object}
}

// Checks names against the real unifi.Network's tags rather than a
// synthetic struct, so a wrong name is the one a descriptor author would
// actually have written.
func TestWireguardFieldNamesAreAttributesOfNetwork(t *testing.T) {
	if problems := resourcekit.WireNameProblems(wireguardSpec(vpnClientWireguardWires())); len(problems) != 0 {
		t.Errorf("the wireguard field names attributes unifi.Network does not have:\n  %v", problems)
	}

	// The trap, as a control: the Go field is WireguardPrivateKey, so a name
	// transcribed from the struct rather than the tag would be
	// wireguard_private_key. Without this, the assertion above would pass
	// against a check that approves anything.
	guessed := slices.Clone(vpnClientWireguardWires())
	guessed[slices.Index(guessed, "x_wireguard_private_key")] = "wireguard_private_key"
	problems := resourcekit.WireNameProblems(wireguardSpec(guessed))
	if len(problems) != 1 {
		t.Fatalf("wireguard_private_key produced %d problem(s), want 1: %v", len(problems), problems)
	}
}

// Encode writes only three wires unconditionally (private key, interface,
// preshared-key flag), so this needs a plan exercising every path, not a
// bare wireguard block.
func TestWireguardFieldPutsAllTenNamesInTheMask(t *testing.T) {
	fields, err := wireguardSpec(vpnClientWireguardWires()).WireFields(wireguardPlanWritingEverything(t))
	if err != nil {
		t.Fatalf("WireFields: %v", err)
	}
	if len(fields) != 10 {
		t.Errorf("the mask carries %d name(s), want 10: %v", len(fields), fields)
	}
	for _, name := range []string{"dhcpd_dns_1", "dhcpd_dns_2", "x_wireguard_private_key"} {
		if !slices.Contains(fields, name) {
			t.Errorf("%s is missing from the mask, so the value is written and never sent", name)
		}
	}
}

// An author who enumerates the wires by grepping the SDK for "Wireguard"
// gets eight, missing the two dhcpd_dns_ names -- Encode still writes them,
// so the values land on the struct, the mask omits them, and the apply
// succeeds having sent neither.
func TestWireguardFieldWithTheDNSNamesMissingWritesThemAndCannotSendThem(t *testing.T) {
	ctx := context.Background()
	incomplete := slices.DeleteFunc(slices.Clone(vpnClientWireguardWires()), func(name string) bool {
		return name == "dhcpd_dns_1" || name == "dhcpd_dns_2"
	})

	network := &ui.Network{}
	if diags := encodeVPNClientWireguard(ctx, wireguardPlanWritingEverything(t).Wireguard, network); diags.HasError() {
		t.Fatalf("Encode: %v", diags)
	}
	// Control: the value really is written, or the absence below proves nothing.
	if derefOrEmpty(network.DHCPDDNS1) != "10.0.0.1" {
		t.Fatalf("Encode did not write dhcpd_dns_1 (%q), so its absence from the mask "+
			"is not a demonstration of anything", derefOrEmpty(network.DHCPDDNS1))
	}

	fields, err := wireguardSpec(incomplete).WireFields(wireguardPlanWritingEverything(t))
	if err != nil {
		t.Fatalf("WireFields: %v", err)
	}
	if slices.Contains(fields, "dhcpd_dns_1") {
		t.Fatal("the incomplete list still masked dhcpd_dns_1; the case is not set up")
	}
	t.Logf("Encode wrote dhcpd_dns_1=%q and the mask of %d name(s) does not carry it: "+
		"the apply succeeds and the controller keeps its old DNS",
		derefOrEmpty(network.DHCPDDNS1), len(fields))
}

func TestWireguardFieldRoundTripsWhatTheControllerReturns(t *testing.T) {
	ctx := context.Background()
	field := vpnClientWireguardField()

	network := &ui.Network{}
	model := wireguardPlan(t)
	if diags := field.ToSDK(ctx, model, network); diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	// Asserted on the struct fields: a symmetric pair writing everything to one
	// field would round trip and be wrong.
	if network.WireguardPrivateKey == nil || *network.WireguardPrivateKey != "privkey" {
		t.Error("private key did not land")
	}
	if network.WireguardInterface == nil || *network.WireguardInterface != "wan" {
		t.Error("interface did not land")
	}
	if derefOrEmpty(network.DHCPDDNS1) != "10.0.0.1" || derefOrEmpty(network.DHCPDDNS2) != "10.0.0.2" {
		t.Errorf("dns servers landed as %q/%q", derefOrEmpty(network.DHCPDDNS1), derefOrEmpty(network.DHCPDDNS2))
	}

	// ToModel's prior is *whatever back.Wireguard already holds*, which on a
	// real Create is the plan (Resource.Create loads data from req.Plan
	// before calling Spec.ToModel) -- not a blank struct, which would read
	// as an import with no prior state and correctly null the echo.
	back := &vpnClientKitModel{Wireguard: model.Wireguard}
	if diags := field.ToModel(ctx, network, back); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	var decoded wireguardModel
	if d := back.Wireguard.As(ctx, &decoded, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatal(d)
	}
	if decoded.Interface.ValueString() != "wan" {
		t.Errorf("interface came back as %q", decoded.Interface.ValueString())
	}
	// The plan's private_key is non-null, so the echo must round-trip.
	if decoded.PrivateKey.ValueString() != "privkey" {
		t.Errorf("private key came back as %q, want %q", decoded.PrivateKey.ValueString(), "privkey")
	}
}

// The controller echoes back whatever private key and preshared key it
// holds -- Encode sent them, so Decode sees them on network -- regardless of
// how the practitioner supplied them. A null prior attribute is the only
// signal that adopting the echo isn't safe: that covers both the
// write-only-managed case (prior.PrivateKey null, prior itself non-null) and
// terraform import, where prior is null outright and every attribute reads
// as unset.
func TestDecodeVPNClientWireguardNeverLeaksAWriteOnlyKeyBackIntoState(t *testing.T) {
	ctx := context.Background()
	echoedKey := "must-not-enter-state-key"
	echoedPSK := "must-not-enter-state-psk"
	network := &ui.Network{
		WireguardPrivateKey:                &echoedKey,
		WireguardClientPresharedKeyEnabled: true,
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

	for _, testCase := range []struct {
		name            string
		prior           types.Object
		wantVersionNull bool
	}{
		{"write-only managed key, prior records the write-only path", writeOnlyPriorObject, false},
		// terraform import: the wireguard object is null on the first Read,
		// not merely a prior with a null private_key.
		{"import: no prior state at all", types.ObjectNull(wireguardModel{}.AttributeTypes()), true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			object, diags := decodeVPNClientWireguard(ctx, network, testCase.prior)
			if diags.HasError() {
				t.Fatalf("Decode: %v", diags)
			}
			var got wireguardModel
			if d := object.As(ctx, &got, basetypes.ObjectAsOptions{}); d.HasError() {
				t.Fatalf("reading back the decoded object: %v", d)
			}
			if !got.PrivateKey.IsNull() {
				t.Errorf("private_key = %q, want null; the controller's echo of a write-only-managed "+
					"key must not enter state", got.PrivateKey.ValueString())
			}
			if !got.PresharedKey.IsNull() {
				t.Errorf("preshared_key = %q, want null; with no prior recording it as adopted, "+
					"the controller's echo must not enter state", got.PresharedKey.ValueString())
			}
			if !got.PrivateKeyWO.IsNull() {
				t.Error("private_key_wo decoded to a non-null value; write-only must never be read back")
			}
			// private_key_wo_version has no wire: it's a rotation counter the
			// provider invents, so a bare refresh can only get it from prior.
			switch {
			case testCase.wantVersionNull && !got.PrivateKeyWOVersion.IsNull():
				t.Errorf("private_key_wo_version = %d, want null; there is no prior to carry it forward",
					got.PrivateKeyWOVersion.ValueInt64())
			case !testCase.wantVersionNull && got.PrivateKeyWOVersion.ValueInt64() != 7:
				t.Errorf("private_key_wo_version = %d, want 7 carried forward from prior state",
					got.PrivateKeyWOVersion.ValueInt64())
			}
		})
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

	object, diags := decodeVPNClientWireguard(ctx, network, priorObject)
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
		WireguardClientPresharedKeyEnabled: true,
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

	object, diags := decodeVPNClientWireguard(ctx, network, priorObject)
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

// wireguardPlanWithout builds the same plan with one member cleared, so the
// conditional-wire cases differ from the ten-name case by exactly the thing
// under test.
func wireguardPlanWithoutDNS(t *testing.T) *vpnClientKitModel {
	t.Helper()
	value := wireguardModel{
		PrivateKey:          types.StringValue("privkey"),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                types.ObjectNull(wireguardPeerModel{}.AttributeTypes()),
		PresharedKeyEnabled: types.BoolValue(false),
		PresharedKey:        types.StringNull(),
		Interface:           types.StringValue("wan"),
		DnsServers:          types.ListNull(types.StringType),
	}
	object, d := types.ObjectValueFrom(context.Background(), value.AttributeTypes(), value)
	if d.HasError() {
		t.Fatal(d)
	}
	return &vpnClientKitModel{Wireguard: object}
}

// go-unifi sends a masked field's zero when the object carries no value, so
// masking dhcpd_dns_1 on an apply with no dns_servers would blank the
// controller's DNS.
func TestWireguardFieldDropsTheDNSNamesWhenNothingWillWriteThem(t *testing.T) {
	ctx := context.Background()
	plan := wireguardPlanWithoutDNS(t)

	// Control first: Encode really does leave them empty, or their absence
	// from the mask below is protecting nothing.
	network := &ui.Network{}
	if diags := encodeVPNClientWireguard(ctx, plan.Wireguard, network); diags.HasError() {
		t.Fatalf("Encode: %v", diags)
	}
	if derefOrEmpty(network.DHCPDDNS1) != "" || derefOrEmpty(network.DHCPDDNS2) != "" {
		t.Fatalf("Encode wrote dhcpd_dns_1=%q dhcpd_dns_2=%q for a plan with no dns_servers; "+
			"this case is not the one it is named for", derefOrEmpty(network.DHCPDDNS1), derefOrEmpty(network.DHCPDDNS2))
	}

	fields, err := wireguardSpec(vpnClientWireguardWires()).WireFields(plan)
	if err != nil {
		t.Fatalf("WireFields: %v", err)
	}
	for _, name := range []string{"dhcpd_dns_1", "dhcpd_dns_2"} {
		if slices.Contains(fields, name) {
			t.Errorf("%s is in the mask although Encode left it empty; the update sends \"\" "+
				"and the controller's DNS is blanked", name)
		}
	}
	// The three unconditional wires still travel: a field masking nothing
	// looks identical to a correct narrowing from here. This plan sets no
	// configuration, no peer and no preshared key, so the five other
	// conditional wires are correctly absent too.
	want := []string{
		"x_wireguard_private_key",
		"wireguard_interface",
		"wireguard_client_preshared_key_enabled",
	}
	if !slices.Equal(fields, want) {
		t.Errorf("the mask carries %v, want exactly the unconditional %v", fields, want)
	}
}

// A configuration file supplies DNS only sometimes, and the mask has to
// follow which sometimes.
func TestWireguardFieldDNSNamesFollowWhatTheConfigurationSupplies(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		content string
		masked  bool
	}{
		{"two DNS entries", "W0ludGVyZmFjZV0KUHJpdmF0ZUtleSA9IGFXUmxiblJwZEhsclpYbHBaR1Z1ZEdsMGVXdGxlV2xrWlc1MGFYUjVNREE9CkFkZHJlc3MgPSAxMC4wLjAuMi8zMgpETlMgPSAxLjEuMS4xLCA4LjguOC44CgpbUGVlcl0KUHVibGljS2V5ID0gY0dWbGNuQjFZbXhwWTJ0bGVYQmxaWEp3ZFdKc2FXTnJaWGx3WldWeU1EQT0KRW5kcG9pbnQgPSAyMDMuMC4xMTMuMTA6NTE4MjAK", true},
		{"a valid file with no DNS", "W0ludGVyZmFjZV0KUHJpdmF0ZUtleSA9IGFXUmxiblJwZEhsclpYbHBaR1Z1ZEdsMGVXdGxlV2xrWlc1MGFYUjVNREE9CkFkZHJlc3MgPSAxMC4wLjAuMi8zMgoKW1BlZXJdClB1YmxpY0tleSA9IGNHVmxjbkIxWW14cFkydGxlWEJsWlhKd2RXSnNhV05yWlhsd1pXVnlNREE9CkVuZHBvaW50ID0gMjAzLjAuMTEzLjEwOjUxODIwCg==", false},
		{"a file that does not parse", "Zm9v", false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			configuration, d := types.ObjectValue(wireguardConfigurationModel{}.AttributeTypes(),
				map[string]attr.Value{
					"content":  types.StringValue(testCase.content),
					"filename": types.StringValue("wg0.conf"),
				})
			if d.HasError() {
				t.Fatal(d)
			}
			plan := wireguardPlanWithoutDNS(t)
			attributes := plan.Wireguard.Attributes()
			attributes["configuration"] = configuration
			object, d := types.ObjectValue(wireguardModel{}.AttributeTypes(), attributes)
			if d.HasError() {
				t.Fatal(d)
			}
			plan.Wireguard = object

			fields, err := wireguardSpec(vpnClientWireguardWires()).WireFields(plan)
			if err != nil {
				t.Fatalf("WireFields: %v", err)
			}
			// Control: a wire that is never conditional must be present in
			// every case, or an empty mask would satisfy the false rows.
			if !slices.Contains(fields, "wireguard_interface") {
				t.Fatalf("the unconditional wires are missing too; the mask is empty: %v", fields)
			}
			for _, name := range []string{"dhcpd_dns_1", "dhcpd_dns_2"} {
				if got := slices.Contains(fields, name); got != testCase.masked {
					t.Errorf("%s masked=%v, want %v", name, got, testCase.masked)
				}
			}
		})
	}
}

// wireguardPlanWritingEverything exercises every path through Encode, so that
// all ten wires are written and all ten must therefore be masked.
//
// peer rather than configuration, because the two are the arms of one switch
// and only one can run. Both write the same four wires; the peer arm needs no
// base64 fixture to parse.
func wireguardPlanWritingEverything(t *testing.T) *vpnClientKitModel {
	t.Helper()
	ctx := context.Background()
	dns, diags := types.ListValueFrom(ctx, types.StringType, []string{"10.0.0.1", "10.0.0.2"})
	if diags.HasError() {
		t.Fatal(diags)
	}
	peer, d := types.ObjectValue(wireguardPeerModel{}.AttributeTypes(), map[string]attr.Value{
		"ip":         types.StringValue("198.51.100.7"),
		"port":       types.Int64Value(51820),
		"public_key": types.StringValue("pubkey"),
	})
	if d.HasError() {
		t.Fatal(d)
	}
	value := wireguardModel{
		PrivateKey:          types.StringValue("privkey"),
		Configuration:       types.ObjectNull(wireguardConfigurationModel{}.AttributeTypes()),
		Peer:                peer,
		PresharedKeyEnabled: types.BoolValue(true),
		PresharedKey:        types.StringValue("psk"),
		Interface:           types.StringValue("wan"),
		DnsServers:          dns,
	}
	object, d := types.ObjectValueFrom(ctx, value.AttributeTypes(), value)
	if d.HasError() {
		t.Fatal(d)
	}
	return &vpnClientKitModel{Wireguard: object}
}

// wireguardWireValues reads the ten wires off an SDK object as comparable
// strings. All ten have a case, not just the conditional ones, because the
// derivation below would otherwise be blind to the missing one and it would
// read as unconditional.
func wireguardWireValues(network *ui.Network) map[string]string {
	text := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	number := func(p *int64) string {
		if p == nil {
			return "<nil>"
		}
		return strconv.FormatInt(*p, 10)
	}
	return map[string]string{
		"x_wireguard_private_key":                text(network.WireguardPrivateKey),
		"wireguard_interface":                    text(network.WireguardInterface),
		"wireguard_client_preshared_key_enabled": strconv.FormatBool(network.WireguardClientPresharedKeyEnabled),
		"wireguard_client_preshared_key":         text(network.WireguardClientPresharedKey),
		"wireguard_client_mode":                  text(network.WireguardClientMode),
		"wireguard_client_peer_public_key":       text(network.WireguardClientPeerPublicKey),
		"wireguard_client_peer_ip":               text(network.WireguardClientPeerIP),
		"wireguard_client_peer_port":             number(network.WireguardClientPeerPort),
		"dhcpd_dns_1":                            text(network.DHCPDDNS1),
		"dhcpd_dns_2":                            text(network.DHCPDDNS2),
	}
}

// writtenWires reports which wires Encode ASSIGNS -- not which are non-zero,
// since a deliberate write of the zero value looks like no write. Encode
// runs over two differently-seeded objects; an assigned field ends up the
// same in both, an untouched one keeps its seed.
func writtenWires(t *testing.T, plan *vpnClientKitModel) []string {
	t.Helper()
	ctx := context.Background()
	encode := func(seed *ui.Network) map[string]string {
		if diags := encodeVPNClientWireguard(ctx, plan.Wireguard, seed); diags.HasError() {
			t.Fatalf("Encode: %v", diags)
		}
		return wireguardWireValues(seed)
	}
	sentinel := "SEEDED-NOT-WRITTEN"
	port := int64(65001)
	first := encode(&ui.Network{})
	second := encode(&ui.Network{
		WireguardPrivateKey:                &sentinel,
		WireguardInterface:                 &sentinel,
		WireguardClientPresharedKeyEnabled: true,
		WireguardClientPresharedKey:        &sentinel,
		WireguardClientMode:                &sentinel,
		WireguardClientPeerPublicKey:       &sentinel,
		WireguardClientPeerIP:              &sentinel,
		WireguardClientPeerPort:            &port,
		DHCPDDNS1:                          &sentinel,
		DHCPDDNS2:                          &sentinel,
	})

	var written []string
	for _, wire := range vpnClientWireguardWires() {
		before, ok := first[wire]
		if !ok {
			t.Fatalf("%s has no reader here, so the derivation cannot see it and it would "+
				"read as unconditional", wire)
		}
		if before == second[wire] {
			written = append(written, wire)
		}
	}
	slices.Sort(written)
	return written
}

// The conditional set is derived from Encode's behaviour rather than from
// the declaration -- taking the population from the declaration would let a
// missing entry simply stop being checked.
func TestTheDeclaredConditionalWiresAreTheOnesEncodeWritesConditionally(t *testing.T) {
	field := vpnClientWireguardField()
	always := writtenWires(t, wireguardPlanWithoutDNS(t))
	everything := writtenWires(t, wireguardPlanWritingEverything(t))

	var derived []string
	for _, wire := range everything {
		if !slices.Contains(always, wire) {
			derived = append(derived, wire)
		}
	}
	slices.Sort(derived)

	declared := conditionalWiresOf(t, field)
	if !slices.Equal(declared, derived) {
		t.Errorf("ConditionalWires declares %v and Encode writes %v conditionally.\n"+
			"A wire Encode writes only sometimes and the descriptor calls unconditional is "+
			"masked with nothing behind it, and go-unifi sends the zero -- the controller's "+
			"value is cleared. One the descriptor calls conditional and Encode always writes "+
			"leaves the mask and the write is silently dropped.", declared, derived)
	}
	if len(derived) == 0 {
		t.Fatal("nothing reads as conditional; the two plans do not differ and this proves nothing")
	}
}

// Each conditional wire is checked in both directions; a predicate that
// always returned false would pass one-way while masking nothing and
// silently dropping every write.
func TestEveryConditionalWireAgreesWithWhatEncodeWrites(t *testing.T) {
	field := vpnClientWireguardField()

	written := func(t *testing.T, plan *vpnClientKitModel, wire string) bool {
		t.Helper()
		return slices.Contains(writtenWires(t, plan), wire)
	}

	// Derived, not listed, for the same reason as the test above.
	conditional := conditionalWiresOf(t, field)
	if len(conditional) == 0 {
		t.Fatal("no conditional wires found; this test cannot fail and is worthless")
	}
	t.Logf("checking %d conditional wire(s) of %d", len(conditional), len(vpnClientWireguardWires()))

	noPaths := wireguardPlanWithoutDNS(t) // no dns_servers, no configuration, no peer, psk off
	allPaths := wireguardPlanWritingEverything(t)

	for _, wire := range conditional {
		t.Run(wire, func(t *testing.T) {
			predicate := field.ConditionalWires[wire]

			if predicate(noPaths.Wireguard) {
				t.Errorf("the predicate says %s will be written for a plan that sets none of "+
					"its paths", wire)
			} else if written(t, noPaths, wire) {
				t.Errorf("the predicate says %s will NOT be written and Encode wrote it; "+
					"the wire leaves the mask and the value is silently dropped", wire)
			}

			if !predicate(allPaths.Wireguard) {
				t.Errorf("the predicate says %s will not be written for a plan that sets "+
					"every path", wire)
			} else if !written(t, allPaths, wire) {
				t.Errorf("the predicate says %s WILL be written and Encode did not; the wire "+
					"joins the mask with nothing behind it and the controller's value is cleared",
					wire)
			}
		})
	}
}

func conditionalWiresOf(
	t *testing.T,
	field resourcekit.ScatteredObjectField[vpnClientKitModel, ui.Network],
) []string {
	t.Helper()
	names := make([]string, 0, len(field.ConditionalWires))
	for name := range field.ConditionalWires {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// vpnClientWireguardBlockAbsent describes a prior state with no wireguard
// block at all -- the shape before the resource ever recorded one, or an
// unpopulated import.
func vpnClientWireguardBlockAbsent() types.Object {
	return types.ObjectNull(wireguardModel{}.AttributeTypes())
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

// vpnClientMaskTestModel builds a full model around one wireguard block.
// Subnet and everything else the mask doesn't care about is left zero.
func vpnClientMaskTestModel(wireguard types.Object) vpnClientKitModel {
	return vpnClientKitModel{
		Name:      types.StringValue("mask-scenario"),
		Enabled:   types.BoolValue(true),
		Wireguard: wireguard,
	}
}

// vpnClientRunDNSMaskScenario is vpn_server's vpnServerRunDNSMaskScenario,
// narrowed to vpnClientKitSpec -- see that function's comment for the
// mechanism this reproduces (final-review.md's Lens C probe).
func vpnClientRunDNSMaskScenario(
	t *testing.T, prior, plan vpnClientKitModel,
) (map[string]bool, *ui.Network) {
	t.Helper()
	ctx := context.Background()
	spec := vpnClientKitSpec()

	priorState := prior
	state := prior
	spec.ApplyPlanToState(&plan, &state)

	fields, err := spec.WireFields(&plan)
	if err != nil {
		t.Fatalf("WireFields: %v", err)
	}

	sdk, diags := spec.ToSDK(ctx, &state)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}

	diags = spec.BeforeSend(ctx, &plan, &state, priorState, sdk, nil)
	if diags.HasError() {
		t.Fatalf("BeforeSend: %v", diags)
	}

	if spec.UnwritableWires != nil {
		unwritable := make(map[string]struct{})
		for _, name := range spec.UnwritableWires(sdk) {
			unwritable[name] = struct{}{}
		}
		kept := fields[:0:0]
		for _, name := range fields {
			if _, drop := unwritable[name]; !drop {
				kept = append(kept, name)
			}
		}
		fields = kept
	}

	mask := make(map[string]bool, len(fields))
	for _, name := range fields {
		mask[name] = true
	}
	return mask, sdk
}

// vpnClientAssertDNSWire is vpn_server's vpnServerAssertDNSWire: wantValue
// nil means "must be absent from the mask"; non-nil means "must be in the
// mask with exactly this value", covering the deliberate "" clear too.
func vpnClientAssertDNSWire(t *testing.T, mask map[string]bool, current *string, wire string, wantValue *string) {
	t.Helper()
	inMask := mask[wire]
	wantInMask := wantValue != nil
	if inMask != wantInMask {
		t.Errorf("%s in mask = %v, want %v", wire, inMask, wantInMask)
		return
	}
	if !wantInMask {
		return
	}
	if current == nil || *current != *wantValue {
		t.Errorf("%s = %v, want a pointer to %q", wire, current, *wantValue)
	}
}

// TestVPNClientDNSMaskAcrossPriorAndPlanShapes is
// TestVPNServerDNSMaskAcrossPriorAndPlanShapes's vpn_client twin, narrowed
// to two slots. dhcpd_dns_1/dhcpd_dns_2 share one ConditionalWires
// predicate (vpnClientWireguardWritesDNS(1), "at least one server"), so
// there is no "prior 2, plan 1" vs "prior 2, plan 0" distinction to make:
// SizeBetween(1,2) forbids an empty dns_servers list at plan time, so that
// shape can never reach this code from a real config.
func TestVPNClientDNSMaskAcrossPriorAndPlanShapes(t *testing.T) {
	strp := func(s string) *string { return &s }

	t.Run("prior 2, plan 1 -- drops the slot the new list no longer covers", func(t *testing.T) {
		prior := vpnClientMaskTestModel(vpnClientWireguardBlockWithServers(t,
			[]string{"1.1.1.1", "2.2.2.2"}))
		plan := vpnClientMaskTestModel(vpnClientWireguardBlockWithServers(t, []string{"9.9.9.9"}))

		mask, sdk := vpnClientRunDNSMaskScenario(t, prior, plan)

		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS1, "dhcpd_dns_1", strp("9.9.9.9"))
		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS2, "dhcpd_dns_2", strp(""))
	})

	t.Run("prior 2, plan omits dns_servers -- untouched, no dns wire at all", func(t *testing.T) {
		prior := vpnClientMaskTestModel(vpnClientWireguardBlockWithServers(t,
			[]string{"1.1.1.1", "2.2.2.2"}))
		plan := vpnClientMaskTestModel(vpnClientWireguardBlockServersOmitted(t))

		mask, sdk := vpnClientRunDNSMaskScenario(t, prior, plan)

		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS1, "dhcpd_dns_1", nil)
		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS2, "dhcpd_dns_2", nil)
	})

	t.Run("prior 1, plan 2 -- growing needs no clear", func(t *testing.T) {
		prior := vpnClientMaskTestModel(vpnClientWireguardBlockWithServers(t, []string{"1.1.1.1"}))
		plan := vpnClientMaskTestModel(vpnClientWireguardBlockWithServers(t,
			[]string{"1.1.1.1", "2.2.2.2"}))

		mask, sdk := vpnClientRunDNSMaskScenario(t, prior, plan)

		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS1, "dhcpd_dns_1", strp("1.1.1.1"))
		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS2, "dhcpd_dns_2", strp("2.2.2.2"))
	})

	t.Run("prior has no wireguard block at all (import), plan 1 -- nothing to clear", func(t *testing.T) {
		prior := vpnClientMaskTestModel(vpnClientWireguardBlockAbsent())
		plan := vpnClientMaskTestModel(vpnClientWireguardBlockWithServers(t, []string{"1.1.1.1"}))

		mask, sdk := vpnClientRunDNSMaskScenario(t, prior, plan)

		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS1, "dhcpd_dns_1", strp("1.1.1.1"))
		vpnClientAssertDNSWire(t, mask, sdk.DHCPDDNS2, "dhcpd_dns_2", nil)
	})
}
