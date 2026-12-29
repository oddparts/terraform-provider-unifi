package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_wireguard_peer "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wireguard_peer"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

func wireguardPeerKitSpec() resourcekit.Spec[wireguardPeerKitModel, ui.WireGuardPeer] {
	return resourcekit.Spec[wireguardPeerKitModel, ui.WireGuardPeer]{
		TypeName: "wireguard_peer",
		Subject:  "WireGuard Peer",
		IDWire:   "_id",
		New:      func() *ui.WireGuardPeer { return &ui.WireGuardPeer{} },
		ID:       func(m *wireguardPeerKitModel) *types.String { return &m.ID },
		Site:     func(m *wireguardPeerKitModel) *types.String { return &m.Site },
		Timeouts: func(m *wireguardPeerKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(wireguardPeerGenFields(), []resourcekit.Field[wireguardPeerKitModel, ui.WireGuardPeer]{
			resourcekit.Extend(resourcekit.Patched(
				resourcekit.StringLikePtrField[wireguardPeerKitModel, ui.WireGuardPeer, types.String]{
					Wire:  "preshared_key",
					Model: func(m *wireguardPeerKitModel) *types.String { return &m.PresharedKey },
					SDK:   func(s *ui.WireGuardPeer) **string { return &s.PresharedKey },
					New:   func(v basetypes.StringValue) types.String { return v },
				}, func(p *ui.WireGuardPeerPatch) *ui.Opt[string] { return &p.PresharedKey }, resourcekit.ClearNull),
				nil, wireguardPeerReadPresharedKey),
		}),
		ClearedWhenEmpty: []string{"preshared_key"},
		// Seeded here as well as in wireguardPeerKitBackend, so a unit test
		// calling ToModel on an unconfigured spec does not dereference nil.
		Backend: resourcekit.Backend[ui.WireGuardPeer]{
			GetID: func(s *ui.WireGuardPeer) string { return s.ID },
			SetID: func(s *ui.WireGuardPeer, id string) { s.ID = id },
		},
		Patch: wireguardPeerPatchBackend(nil),
	}
}

// wireguardPeerReadPresharedKey tells a cleared pre-shared key from a missing one,
// which the pointer field reads alike.
func wireguardPeerReadPresharedKey(
	_ context.Context, sdk *ui.WireGuardPeer, in resourcekit.Received[wireguardPeerKitModel], model *wireguardPeerKitModel,
) diag.Diagnostics {
	if sdk.PresharedKey != nil && *sdk.PresharedKey == "" && in.Known.PresharedKey.ValueString() != "" {
		model.PresharedKey = types.StringValue("")
	}
	return nil
}

func wireguardPeerKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_wireguard_peer.WireguardPeerResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

// wireguardPeerKitList carries ONLY ConfigSchema, as client's does: the list
// config takes the parent network_id, which the kit's uniform ListConfig
// cannot decode, so this surface supplies its own List method and the kit's
// Filters and DisplayName would be configured and never read.
func wireguardPeerKitList() resourcekit.ListSpec[ui.WireGuardPeer] {
	return resourcekit.ListSpec[ui.WireGuardPeer]{
		ConfigSchema: func(ctx context.Context) listschema.Schema {
			s := resourcekit.ListSchema("WireGuard peers", []string{"name"})(ctx)
			s.MarkdownDescription = "List WireGuard peers of a WireGuard server network."
			s.Attributes["network_id"] = listschema.StringAttribute{
				MarkdownDescription: "The ID of the WireGuard server network to list peers from.",
				Required:            true,
			}
			s.Attributes["site"] = listschema.StringAttribute{
				MarkdownDescription: "The name of the site the WireGuard server belongs to.",
				Optional:            true,
			}
			return s
		},
	}
}

// wireguardPeerKitBackend binds the peer collection nested under one
// WireGuard server network. Its closures need the parent network, which
// (site, id) cannot carry -- the resource's own methods resolve it and bind
// this backend scoped to it before delegating (see wireguard_peer_resource.go).
func wireguardPeerKitBackend(
	client *ui.ApiClient,
	networkID string,
) resourcekit.Backend[ui.WireGuardPeer] {
	return resourcekit.Backend[ui.WireGuardPeer]{
		Read: func(ctx context.Context, site, id string) (*ui.WireGuardPeer, error) {
			return client.GetWireGuardPeer(ctx, site, networkID, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteWireGuardPeer(ctx, site, networkID, id)
		},
		List: func(ctx context.Context, site string) ([]ui.WireGuardPeer, error) {
			return client.ListWireGuardPeers(ctx, site, networkID)
		},
		GetID: func(s *ui.WireGuardPeer) string { return s.ID },
		SetID: func(s *ui.WireGuardPeer, id string) { s.ID = id },
	}
}

func wireguardPeerPatchBackend(client *ui.ApiClient) resourcekit.Patcher[wireguardPeerKitModel, ui.WireGuardPeer] {
	return resourcekit.PatchBackend[wireguardPeerKitModel, ui.WireGuardPeer, ui.WireGuardPeerPatch]{
		Create: resourcekit.CreateFrom[wireguardPeerKitModel, ui.WireGuardPeer, ui.WireGuardPeerPatch](
			func(ctx context.Context, site string, in *ui.WireGuardPeer) (*ui.WireGuardPeer, error) {
				// The URL names the network, so the body does not.
				parent := util.OrZero(in.NetworkID)
				in.NetworkID = new("")
				return client.CreateWireGuardPeer(ctx, site, parent, in)
			}),
		Patch: func(ctx context.Context, site, id string, p *ui.WireGuardPeerPatch) (*ui.WireGuardPeer, error) {
			networkID, _ := p.NetworkID.Get()
			return client.PatchWireGuardPeer(ctx, site, networkID, id, p)
		},
	}
}
