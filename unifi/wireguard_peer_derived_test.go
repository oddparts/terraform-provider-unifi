package unifi

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// preshared_key is written when the plan holds one and left out otherwise, so
// an update that does not name it keeps the controller's key. A read that
// leaves the key out, as the controller does while none is set, is null.
func TestWireguardPeerPresharedKeyRoundTrips(t *testing.T) {
	ctx := context.Background()
	spec := wireguardPeerKitSpec()

	model := &wireguardPeerKitModel{
		Name:         types.StringValue("p"),
		InterfaceIP:  types.StringValue("10.0.0.2"),
		PublicKey:    types.StringValue("k=="),
		AllowedIPs:   types.ListNull(types.StringType),
		PresharedKey: types.StringValue("psk=="),
	}
	got, diags := spec.ToSDK(ctx, model)
	if diags.HasError() {
		t.Fatalf("ToSDK() errors: %v", diags)
	}
	if got.PresharedKey == nil || *got.PresharedKey != "psk==" {
		t.Errorf("PresharedKey = %v, want psk==", got.PresharedKey)
	}
	mask, err := spec.WireFields(model)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(mask, "preshared_key") {
		t.Errorf("mask %v does not carry a configured preshared_key", mask)
	}

	model.PresharedKey = types.StringUnknown()
	got, diags = spec.ToSDK(ctx, model)
	if diags.HasError() {
		t.Fatalf("ToSDK() errors: %v", diags)
	}
	if got.PresharedKey != nil {
		t.Errorf("PresharedKey = %q for an unknown plan value, want it left out", *got.PresharedKey)
	}
	if mask, _ = spec.WireFields(model); slices.Contains(mask, "preshared_key") {
		t.Errorf("mask %v names preshared_key with no value to send", mask)
	}

	var read wireguardPeerKitModel
	if diags := spec.ToModel(ctx, &unifi.WireGuardPeer{ID: "x"}, &read, "default"); diags.HasError() {
		t.Fatalf("ToModel() errors: %v", diags)
	}
	if !read.PresharedKey.IsNull() {
		t.Errorf("PresharedKey = %v for a read without the key, want null", read.PresharedKey)
	}
}

// The Computed-only attributes are read from the controller and never sent,
// even when state holds a value for them.
func TestWireguardPeerComputedOnlyAttributesAreNeverWritten(t *testing.T) {
	ctx := context.Background()
	spec := wireguardPeerKitSpec()

	var model wireguardPeerKitModel
	if diags := spec.ToModel(ctx, &unifi.WireGuardPeer{
		ID: "x", Name: new("p"), InterfaceIP: new("10.0.0.2"), PublicKey: new("k=="),
		InterfaceIPV6: new("fd00::2"), LegacyID: new("legacy"), UlpUserID: new("user"),
	}, &model, "default"); diags.HasError() {
		t.Fatalf("ToModel() errors: %v", diags)
	}
	for name, value := range map[string]types.String{
		"interface_ipv6": model.InterfaceIPv6, "legacy_id": model.LegacyID, "ulp_user_id": model.UlpUserID,
	} {
		if value.IsNull() {
			t.Errorf("%s read as null", name)
		}
	}
	got, diags := spec.ToSDK(ctx, &model)
	if diags.HasError() {
		t.Fatalf("ToSDK() errors: %v", diags)
	}
	if util.OrZero(got.InterfaceIPV6) != "" || util.OrZero(got.LegacyID) != "" || util.OrZero(got.UlpUserID) != "" {
		t.Errorf("Computed-only values were encoded: %q %q %q", util.OrZero(got.InterfaceIPV6), util.OrZero(got.LegacyID), util.OrZero(got.UlpUserID))
	}
	mask, err := spec.WireFields(&model)
	if err != nil {
		t.Fatal(err)
	}
	for _, wire := range []string{"interface_ipv6", "legacy_id", "ulp_user_id"} {
		if slices.Contains(mask, wire) {
			t.Errorf("mask %v names Computed-only %s", mask, wire)
		}
	}
}
