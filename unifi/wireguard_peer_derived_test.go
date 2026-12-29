package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"oddparts.dev/go-unifi/unifi"
)

// preshared_key is written when the plan holds one and left out otherwise, so
// an update that does not name it keeps the controller's key. A read that
// leaves the key out, as the controller does while none is set, is null.
func TestWireguardPeerPresharedKeyRoundTrips(t *testing.T) {
	ctx := context.Background()
	spec := wireguardPeerKitSpec()

	model := &wireguardPeerKitModel{
		Name:        types.StringValue("p"),
		InterfaceIP: types.StringValue("10.0.0.2"),
		PublicKey:   types.StringValue("k=="),
		AllowedIPs:  types.ListNull(types.StringType),
	}
	for _, test := range []struct {
		key  types.String
		sent any
	}{
		{types.StringValue("psk=="), "psk=="},
		{types.StringUnknown(), nil},
	} {
		model.PresharedKey = test.key
		body, diags := spec.PatchBody(ctx, model, nil)
		if diags.HasError() {
			t.Fatalf("PatchBody() errors: %v", diags)
		}
		if body["preshared_key"] != test.sent {
			t.Errorf("preshared_key %s sends %v, want %v", test.key, body["preshared_key"], test.sent)
		}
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
	body, diags := spec.PatchBody(ctx, &model, nil)
	if diags.HasError() {
		t.Fatalf("PatchBody() errors: %v", diags)
	}
	if body["name"] != "p" {
		t.Errorf("sent %v, want the name", body)
	}
	for _, wire := range []string{"interface_ipv6", "legacy_id", "ulp_user_id"} {
		if value, sent := body[wire]; sent {
			t.Errorf("Computed-only %s was sent as %v", wire, value)
		}
	}
}
