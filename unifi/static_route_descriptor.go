package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/iptypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	resource_static_route "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_static_route"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// isRouteType builds the write predicate for a route-type-specific field.
// Nothing else suppresses them: the ConfigValidators check that network and
// next_hop share an IP version, not which field belongs to which route type,
// so without this the kit would send whatever the plan happened to hold.
func isRouteType(want string) func(*staticRouteKitModel) bool {
	return func(m *staticRouteKitModel) bool { return m.Type.ValueString() == want }
}

func staticRouteKitSpec() resourcekit.Spec[staticRouteKitModel, ui.Routing] {
	return resourcekit.Spec[staticRouteKitModel, ui.Routing]{
		Patch:    staticRoutePatchBackend(nil),
		TypeName: "static_route",
		Subject:  "Static Route",
		New:      func() *ui.Routing { return &ui.Routing{Type: new("static-route")} },
		ID:       func(m *staticRouteKitModel) *types.String { return &m.ID },
		Site:     func(m *staticRouteKitModel) *types.String { return &m.Site },
		Timeouts: func(m *staticRouteKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(staticRouteGenFields(), []resourcekit.Field[staticRouteKitModel, ui.Routing]{
			// Custom-typed and conditional: the only field that is both.
			resourcekit.Patched(resourcekit.StringLikeField[staticRouteKitModel, ui.Routing, iptypes.IPAddress]{
				Wire:  "static-route_nexthop",
				Model: func(m *staticRouteKitModel) *iptypes.IPAddress { return &m.NextHop },
				SDK:   func(s *ui.Routing) **string { return &s.StaticRouteNexthop },
				New: func(v basetypes.StringValue) iptypes.IPAddress {
					return iptypes.IPAddress{StringValue: v}
				},
				Elide:     resourcekit.NullZero,
				WriteWhen: isRouteType("nexthop-route"),
			}, func(p *ui.RoutingPatch) *ui.Opt[string] { return &p.StaticRouteNexthop }),
			resourcekit.Patched(resourcekit.StringField[staticRouteKitModel, ui.Routing]{
				Wire:      "static-route_interface",
				Model:     func(m *staticRouteKitModel) *types.String { return &m.Interface },
				SDK:       func(s *ui.Routing) **string { return &s.StaticRouteInterface },
				Elide:     resourcekit.NullZero,
				WriteWhen: isRouteType("interface-route"),
			}, func(p *ui.RoutingPatch) *ui.Opt[string] { return &p.StaticRouteInterface }),
			// No Elide, because the default replaces it: an empty read
			// reports "default" (ReadDefault below), so there's no zero left
			// for an elision to judge.
			resourcekit.Patched(resourcekit.StringField[staticRouteKitModel, ui.Routing]{
				Wire:        "gateway_type",
				Model:       func(m *staticRouteKitModel) *types.String { return &m.GatewayType },
				SDK:         func(s *ui.Routing) **string { return &s.GatewayType },
				ReadDefault: "default",
			}, func(p *ui.RoutingPatch) *ui.Opt[string] { return &p.GatewayType }),
		}),
		// Seeded here as well as in staticRouteKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Routing]{
			GetID: func(s *ui.Routing) string { return s.ID },
			SetID: func(s *ui.Routing, id string) { s.ID = id },
		},
	}
}

func staticRouteKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_static_route.StaticRouteResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         2,
		IdentityVersion: 3,
		Rewrite:         liftGroups("gateway"),
	}
}

func staticRouteKitList() resourcekit.ListSpec[ui.Routing] {
	return resourcekit.ListSpec[ui.Routing]{
		ConfigSchema: resourcekit.ListSchema("static routes", []string{"name", "type"}),
		DisplayName: func(s *ui.Routing) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.Routing) string{
			"name": func(s *ui.Routing) string { return util.OrZero(s.Name) },
			"type": func(s *ui.Routing) string { return util.OrZero(s.StaticRouteType) },
		},
	}
}

func staticRouteKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Routing] {
	return resourcekit.Backend[ui.Routing]{
		Read: func(ctx context.Context, site, id string) (*ui.Routing, error) {
			return client.GetRouting(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteRouting(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.Routing, error) {
			return client.ListRouting(ctx, site)
		},
		GetID: func(s *ui.Routing) string { return s.ID },
		SetID: func(s *ui.Routing, id string) { s.ID = id },
	}
}

func staticRoutePatchBackend(client *ui.ApiClient) resourcekit.Patcher[staticRouteKitModel, ui.Routing] {
	create := resourcekit.CreateFrom[staticRouteKitModel, ui.Routing, ui.RoutingPatch](client.CreateRouting)
	return resourcekit.PatchBackend[staticRouteKitModel, ui.Routing, ui.RoutingPatch]{
		Create: func(
			ctx context.Context, site string, c resourcekit.Change[staticRouteKitModel], p *ui.RoutingPatch,
		) (*ui.Routing, error) {
			p.Type = ui.Set("static-route")
			return create(ctx, site, c, p)
		},
		Patch: client.PatchRouting,
	}
}
