package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/cidrtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_vpn_client "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_client"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

func vpnClientKitSpec() resourcekit.Spec[vpnClientKitModel, ui.Network] {
	return resourcekit.Spec[vpnClientKitModel, ui.Network]{
		Patch:            vpnClientPatchBackend(nil),
		TypeName:         "vpn_client",
		Subject:          "VPN Client",
		ID:               func(m *vpnClientKitModel) *types.String { return &m.ID },
		Site:             func(m *vpnClientKitModel) *types.String { return &m.Site },
		Timeouts:         func(m *vpnClientKitModel) *timeouts.Value { return &m.Timeouts },
		ClearedWhenEmpty: []string{"wireguard.private_key", "wireguard.preshared_key"},
		Fields: resourcekit.Override(vpnClientGenFields(), []resourcekit.Field[vpnClientKitModel, ui.Network]{
			resourcekit.Patched(resourcekit.StringLikePtrField[vpnClientKitModel, ui.Network, cidrtypes.IPv4Prefix]{
				Wire:  "ip_subnet",
				Model: func(m *vpnClientKitModel) *cidrtypes.IPv4Prefix { return &m.Subnet },
				SDK:   func(s *ui.Network) **string { return &s.IPSubnet },
				New: func(v basetypes.StringValue) cidrtypes.IPv4Prefix {
					return cidrtypes.IPv4Prefix{StringValue: v}
				},
			}, func(p *ui.VPNClientPatch) *ui.Opt[string] { return &p.IPSubnet }),
			resourcekit.CustomField[vpnClientKitModel, ui.Network, ui.VPNClientPatch]{
				Wires: []string{"vpn_type"},
				Write: func(_ context.Context, _ resourcekit.Change[vpnClientKitModel], p *ui.VPNClientPatch) diag.Diagnostics {
					p.VPNType = ui.Set(*newVPNClient().VPNType)
					return nil
				},
			},
			// Declared inline, not via a helper: the mapping reader parses a Fields
			// entry as a composite literal, so indirection would hide these wire
			// names and their attributes would silently stop applying.
			resourcekit.CustomField[vpnClientKitModel, ui.Network, ui.VPNClientPatch]{
				Wires: []string{
					"x_wireguard_private_key",
					"wireguard_interface",
					"wireguard_client_preshared_key_enabled",
					"wireguard_client_preshared_key",
					"wireguard_client_mode",
					"wireguard_client_peer_public_key",
					"wireguard_client_peer_ip",
					"wireguard_client_peer_port",
					"dhcpd_dns_1",
					"dhcpd_dns_2",
				},
				Write: vpnClientWriteWireguard,
				Read:  vpnClientReadWireguard,
			},
		}),
		Backend: resourcekit.Backend[ui.Network]{
			GetID: func(s *ui.Network) string { return s.ID },
			SetID: func(s *ui.Network, id string) { s.ID = id },
		},
	}
}

// newVPNClient holds what makes a network a WireGuard client.
func newVPNClient() *ui.Network {
	network := &ui.Network{}
	vpnClientBranch(network)
	return network
}

func vpnClientKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_vpn_client.VpnClientResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

func vpnClientKitList() resourcekit.ListSpec[ui.Network] {
	return resourcekit.ListSpec[ui.Network]{
		ConfigSchema: resourcekit.ListSchema("VPN clients", []string{"name"}),
		DisplayName: func(s *ui.Network) string {
			if s.Name != nil && *s.Name != "" {
				return *s.Name
			}
			return s.ID
		},
		Filters: map[string]func(*ui.Network) string{
			"name": func(s *ui.Network) string {
				if s.Name == nil {
					return ""
				}
				return *s.Name
			},
		},
	}
}

func vpnClientKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return client.GetNetwork(ctx, site, id)
		},
		// The controller's delete call requires the network's name, which
		// Backend.Delete's site/id signature doesn't carry, so this reads it first.
		Delete: func(ctx context.Context, site, id string) error {
			existing, err := client.GetNetwork(ctx, site, id)
			if err != nil {
				return err
			}
			name := ""
			if existing.Name != nil {
				name = *existing.Name
			}
			return client.DeleteNetwork(ctx, site, id, name)
		},
		List: func(ctx context.Context, site string) ([]ui.Network, error) {
			return client.ListNetwork(ctx, site)
		},
		GetID: func(s *ui.Network) string { return s.ID },
		SetID: func(s *ui.Network, id string) { s.ID = id },
	}
}

func vpnClientPatchBackend(client *ui.ApiClient) resourcekit.Patcher[vpnClientKitModel, ui.Network] {
	return resourcekit.PatchBackend[vpnClientKitModel, ui.Network, ui.VPNClientPatch]{
		Create: resourcekit.CreateFrom[vpnClientKitModel, ui.Network, ui.VPNClientPatch](
			func(ctx context.Context, site string, in *ui.Network) (*ui.Network, error) {
				vpnClientBranch(in)
				return client.CreateNetwork(ctx, site, in)
			}),
		Patch: client.PatchNetworkVPNClient,
	}
}
