package unifi

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/iptypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_site_to_site_vpn "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_site_to_site_vpn"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// The model stays hand-written: Schema injects pre_shared_key_wo (a
// write-only attribute the generated schema does not carry), and the
// framework requires the model to cover it.
type siteToSiteVpnKitModel struct {
	ID                    types.String         `tfsdk:"id"`
	Site                  types.String         `tfsdk:"site"`
	Name                  types.String         `tfsdk:"name"`
	Enabled               types.Bool           `tfsdk:"enabled"`
	Interface             types.String         `tfsdk:"interface"`
	PeerIP                iptypes.IPv4Address  `tfsdk:"peer_ip"`
	LocalIP               iptypes.IPv4Address  `tfsdk:"local_ip"`
	KeyExchange           types.String         `tfsdk:"key_exchange"`
	PreSharedKey          types.String         `tfsdk:"pre_shared_key"`
	PreSharedKeyWO        types.String         `tfsdk:"pre_shared_key_wo"`
	PreSharedKeyWOVersion types.Int64          `tfsdk:"pre_shared_key_wo_version"`
	RemoteSubnets         types.List           `tfsdk:"remote_subnets"`
	Profile               types.String         `tfsdk:"profile"`
	IKEEncryption         types.String         `tfsdk:"ike_encryption"`
	IKEHash               types.String         `tfsdk:"ike_hash"`
	IKEDhGroup            types.Int64          `tfsdk:"ike_dh_group"`
	IKELifetime           timetypes.GoDuration `tfsdk:"ike_lifetime"`
	ESPEncryption         types.String         `tfsdk:"esp_encryption"`
	ESPHash               types.String         `tfsdk:"esp_hash"`
	ESPDhGroup            types.Int64          `tfsdk:"esp_dh_group"`
	ESPLifetime           timetypes.GoDuration `tfsdk:"esp_lifetime"`
	PFS                   types.Bool           `tfsdk:"pfs"`
	DynamicRouting        types.Bool           `tfsdk:"dynamic_routing"`
	RouteDistance         types.Int64          `tfsdk:"route_distance"`
	Timeouts              timeouts.Value       `tfsdk:"timeouts"`
}

type s2sModel = siteToSiteVpnKitModel

func siteToSiteVPNKitSpec() resourcekit.Spec[s2sModel, ui.Network] {
	return resourcekit.Spec[s2sModel, ui.Network]{
		TypeName: "site_to_site_vpn",
		Subject:  "Site-to-Site VPN",
		New:      newSiteToSiteVPN,
		ID:       func(m *s2sModel) *types.String { return &m.ID },
		Site:     func(m *s2sModel) *types.String { return &m.Site },
		Timeouts: func(m *s2sModel) *timeouts.Value { return &m.Timeouts },

		Fields: resourcekit.Override(siteToSiteVpnGenFields(), []resourcekit.Field[siteToSiteVpnKitModel, ui.Network]{
			resourcekit.Patched(resourcekit.StringLikePtrField[s2sModel, ui.Network, iptypes.IPv4Address]{
				Wire:  "ipsec_peer_ip",
				Model: func(m *s2sModel) *iptypes.IPv4Address { return &m.PeerIP },
				SDK:   func(s *ui.Network) **string { return &s.IPSecPeerIP },
				New: func(v basetypes.StringValue) iptypes.IPv4Address {
					return iptypes.IPv4Address{StringValue: v}
				},
			}, func(p *ui.SiteVPNPatch) *ui.Opt[string] { return &p.IPSecPeerIP }),
			resourcekit.Patched(resourcekit.StringLikePtrField[s2sModel, ui.Network, iptypes.IPv4Address]{
				Wire:  "ipsec_local_ip",
				Model: func(m *s2sModel) *iptypes.IPv4Address { return &m.LocalIP },
				SDK:   func(s *ui.Network) **string { return &s.IPSecLocalIP },
				New: func(v basetypes.StringValue) iptypes.IPv4Address {
					return iptypes.IPv4Address{StringValue: v}
				},
			}, func(p *ui.SiteVPNPatch) *ui.Opt[string] { return &p.IPSecLocalIP }),
			resourcekit.Patched(resourcekit.DurationPtrField[s2sModel, ui.Network]{
				Wire:  "ipsec_ike_lifetime",
				Model: func(m *s2sModel) *timetypes.GoDuration { return &m.IKELifetime },
				SDK:   func(s *ui.Network) **int64 { return &s.IPSecIkeLifetime },
				Units: time.Second,
				// A pointer to zero reads back as "0s", which is what
				// util.DurationPtrValue produced.
				Elide: resourcekit.KeepZero,
			}, func(p *ui.SiteVPNPatch) *ui.Opt[int64] { return &p.IPSecIkeLifetime }),
			resourcekit.Patched(resourcekit.DurationPtrField[s2sModel, ui.Network]{
				Wire:  "ipsec_esp_lifetime",
				Model: func(m *s2sModel) *timetypes.GoDuration { return &m.ESPLifetime },
				SDK:   func(s *ui.Network) **int64 { return &s.IPSecEspLifetime },
				Units: time.Second,
				// A pointer to zero reads back as "0s", which is what
				// util.DurationPtrValue produced.
				Elide: resourcekit.KeepZero,
			}, func(p *ui.SiteVPNPatch) *ui.Opt[int64] { return &p.IPSecEspLifetime }),
			resourcekit.SecretField[s2sModel, ui.Network, ui.SiteVPNPatch]{
				Wire:      "x_ipsec_pre_shared_key",
				Model:     func(m *s2sModel) *types.String { return &m.PreSharedKey },
				WriteOnly: func(m *s2sModel) *types.String { return &m.PreSharedKeyWO },
				SDK:       func(s *ui.Network) **string { return &s.IPSecPreSharedKey },
				Patch:     func(p *ui.SiteVPNPatch) *ui.Opt[string] { return &p.IPSecPreSharedKey },
			},
		}),
		// Seeded here as well as in siteToSiteVPNKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Network]{
			GetID: func(s *ui.Network) string { return s.ID },
			SetID: func(s *ui.Network, id string) { s.ID = id },
		},
		Patch: siteToSiteVPNPatchBackend(nil),
	}
}

// newSiteToSiteVPN holds what makes a network a site-to-site VPN.
func newSiteToSiteVPN() *ui.Network {
	return &ui.Network{Purpose: new(ui.PurposeSiteVPN), VPNType: ui.Ptr("ipsec-vpn")}
}

func siteToSiteVPNKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_site_to_site_vpn.SiteToSiteVpnResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         3,
		IdentityVersion: 3,
		Rewrite:         liftGroups("esp", "ike"),
	}
}

func siteToSiteVPNKitList() resourcekit.ListSpec[ui.Network] {
	return resourcekit.ListSpec[ui.Network]{
		ConfigSchema: resourcekit.ListSchema("site-to-site VPN networks", []string{"name"}),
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

func siteToSiteVPNKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Network] {
	return resourcekit.Backend[ui.Network]{
		Read: func(ctx context.Context, site, id string) (*ui.Network, error) {
			return client.GetNetwork(ctx, site, id)
		},
		// Delete's body carries the name, which the kit's Delete signature
		// doesn't pass, so this reads the object for it. Whether the
		// controller truly requires the name isn't verifiable from code, so
		// it isn't dropped to save a round trip on the one operation with no
		// way back.
		Delete: func(ctx context.Context, site, id string) error {
			existing, err := client.GetNetwork(ctx, site, id)
			if err != nil {
				return err
			}
			var name string
			if existing.Name != nil {
				name = *existing.Name
			}
			return client.DeleteNetwork(ctx, site, id, name)
		},
		// Lists every network and narrows to this purpose: the controller has
		// one networkconf endpoint for all seven kinds, so without the filter
		// a site-to-site VPN list would return corporate LANs as well.
		List: func(ctx context.Context, site string) ([]ui.Network, error) {
			all, err := client.ListNetwork(ctx, site)
			if err != nil {
				return nil, err
			}
			out := make([]ui.Network, 0, len(all))
			for _, n := range all {
				if util.OrZero(n.Purpose) == ui.PurposeSiteVPN {
					out = append(out, n)
				}
			}
			return out, nil
		},
		GetID: func(s *ui.Network) string { return s.ID },
		SetID: func(s *ui.Network, id string) { s.ID = id },
	}
}

func siteToSiteVPNPatchBackend(client *ui.ApiClient) resourcekit.Patcher[s2sModel, ui.Network] {
	return resourcekit.PatchBackend[s2sModel, ui.Network, ui.SiteVPNPatch]{
		Create: resourcekit.CreateFrom[s2sModel, ui.Network, ui.SiteVPNPatch](
			func(ctx context.Context, site string, in *ui.Network) (*ui.Network, error) {
				kind := newSiteToSiteVPN()
				in.Purpose, in.VPNType = kind.Purpose, kind.VPNType
				return client.CreateNetwork(ctx, site, in)
			}),
		Patch: client.PatchNetworkSiteVPN,
	}
}
