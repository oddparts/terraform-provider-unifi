package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_firewall_zone "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_zone"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// firewallZoneKitSpec: every value is read off the mapping artifact joined to
// the bootstrap on structural_name, except the SDK method names.
//
// The three read-only fields are the point of this descriptor: _id, zone_key
// and default_zone are computed in the policy, and marking them ReadOnly is
// what stops the generated path asking the controller to accept values it is
// itself the author of.
func firewallZoneKitSpec() resourcekit.Spec[firewallZoneKitModel, ui.FirewallZone] {
	return resourcekit.Spec[firewallZoneKitModel, ui.FirewallZone]{
		TypeName: "firewall_zone",
		Subject:  "Firewall Zone",
		IDWire:   "_id",
		New:      func() *ui.FirewallZone { return &ui.FirewallZone{} },
		ID:       func(m *firewallZoneKitModel) *types.String { return &m.ID },
		Site:     func(m *firewallZoneKitModel) *types.String { return &m.Site },
		Timeouts: func(m *firewallZoneKitModel) *timeouts.Value { return &m.Timeouts },
		// The documented import handle also accepts "name=<zone name>" (and
		// "site:name=<zone name>"), for the built-in zones -- Hotspot, Internal,
		// ... -- whose id is controller-assigned and not known up front; see
		// Spec.Name and firewallZoneKitBackend's ReadByName.
		Name: func(m *firewallZoneKitModel) *types.String { return &m.Name },
		Fields: resourcekit.Override(firewallZoneGenFields(), []resourcekit.Field[firewallZoneKitModel, ui.FirewallZone]{
			// Computed-only: go-unifi publishes no write evidence for it.
			resourcekit.ReadOnly[firewallZoneKitModel, ui.FirewallZone](
				resourcekit.ObjectField[firewallZoneKitModel, ui.FirewallZone, ui.FirewallZoneCloudTemplate]{
					Wire:      "cloud_template",
					Model:     func(m *firewallZoneKitModel) *types.Object { return &m.CloudTemplate },
					SDK:       func(s *ui.FirewallZone) **ui.FirewallZoneCloudTemplate { return &s.CloudTemplate },
					AttrTypes: firewallZoneCloudTemplateAttrTypes,
					Encode: func(context.Context, types.Object) (*ui.FirewallZoneCloudTemplate, diag.Diagnostics) {
						return nil, nil
					},
					Decode: func(ctx context.Context, e *ui.FirewallZoneCloudTemplate) (types.Object, diag.Diagnostics) {
						return types.ObjectValueFrom(ctx, firewallZoneCloudTemplateAttrTypes,
							firewallZoneCloudTemplateModel(cloudTemplateModelOf(cloudTemplateValues(*e))))
					},
					Elide: resourcekit.KeepZero,
				}),
			resourcekit.ReadOnly[firewallZoneKitModel, ui.FirewallZone](
				resourcekit.StringField[firewallZoneKitModel, ui.FirewallZone]{
					Wire:  "zone_key",
					Model: func(m *firewallZoneKitModel) *types.String { return &m.ZoneKey },
					SDK:   func(s *ui.FirewallZone) **string { return &s.ZoneKey },
					Elide: resourcekit.KeepZero,
				}),
			// Pointer bool, and the bootstrap is what says so: default_zone is
			// the one field of the twelve marked pointer. Read through BoolField
			// it would turn "the controller did not say" into "the controller
			// said false".
			resourcekit.ReadOnly[firewallZoneKitModel, ui.FirewallZone](
				resourcekit.BoolPtrField[firewallZoneKitModel, ui.FirewallZone]{
					Wire:  "default_zone",
					Model: func(m *firewallZoneKitModel) *types.Bool { return &m.DefaultZone },
					SDK:   func(s *ui.FirewallZone) **bool { return &s.DefaultZone },
				}),
		}),
		Patch: firewallZonePatchBackend(nil),
	}
}

// firewallZoneKitSchema is the schema half. No version and no upgraders: this
// surface has never migrated its state shape.
func firewallZoneKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_firewall_zone.FirewallZoneResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

func firewallZoneKitList() resourcekit.ListSpec[ui.FirewallZone] {
	return resourcekit.ListSpec[ui.FirewallZone]{
		ConfigSchema: resourcekit.ListSchema("firewall zones", []string{"name"}),
		DisplayName: func(s *ui.FirewallZone) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.FirewallZone) string{
			"name": func(s *ui.FirewallZone) string { return util.OrZero(s.Name) },
		},
	}
}

// firewallZoneKitBackend binds the spec to a client. The masked
// UpdateFirewallZoneFields sends only the fields the plan set, so the three
// computed attributes -- _id, zone_key, default_zone -- are never offered
// back to the controller that authored them.
func firewallZoneKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.FirewallZone] {
	return resourcekit.Backend[ui.FirewallZone]{
		Read: func(ctx context.Context, site, id string) (*ui.FirewallZone, error) {
			return client.GetFirewallZone(ctx, site, id)
		},
		// ReadByName resolves a name-based import: go-unifi has no
		// GetFirewallZoneByName (unlike GetNetworkByName/GetWLANByName), so
		// this scans ListFirewallZone instead, and refuses an ambiguous name
		// rather than returning whichever match came first.
		ReadByName: func(ctx context.Context, site, name string) (*ui.FirewallZone, error) {
			zones, err := client.ListFirewallZone(ctx, site)
			if err != nil {
				return nil, err
			}
			var found *ui.FirewallZone
			for i := range zones {
				if util.OrZero(zones[i].Name) != name {
					continue
				}
				if found != nil {
					return nil, fmt.Errorf(
						"multiple firewall zones named %q on site %q; import by id instead",
						name, site)
				}
				found = &zones[i]
			}
			if found == nil {
				return nil, &ui.NotFoundError{Type: "FirewallZone", Attr: "Name", Value: name}
			}
			return found, nil
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteFirewallZone(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.FirewallZone, error) {
			return client.ListFirewallZone(ctx, site)
		},
		GetID: func(s *ui.FirewallZone) string { return s.ID },
		SetID: func(s *ui.FirewallZone, id string) { s.ID = id },
	}
}

func firewallZonePatchBackend(client *ui.ApiClient) resourcekit.Patcher[firewallZoneKitModel, ui.FirewallZone] {
	return resourcekit.PatchBackend[firewallZoneKitModel, ui.FirewallZone, ui.FirewallZonePatch]{
		Create: resourcekit.CreateFrom[firewallZoneKitModel, ui.FirewallZone, ui.FirewallZonePatch](client.CreateFirewallZone),
		Patch:  client.PatchFirewallZone,
	}
}
