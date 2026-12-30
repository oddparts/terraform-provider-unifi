package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	resource_site "oddparts.dev/terraform-provider-unifi/internal/generated/resource_site"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

// The model stays hand-written: the schema has no site attribute, and the
// untagged dummy member below is what Spec.Site points at.
type siteKitModel struct {
	ID          types.String   `tfsdk:"id"`
	Name        types.String   `tfsdk:"name"`
	Description types.String   `tfsdk:"description"`
	Timeouts    timeouts.Value `tfsdk:"timeouts"`

	site types.String
}

// sitePatch is the SDK's patch with the name update-site is addressed by.
type sitePatch struct {
	ui.SitePatch
	name string
}

func siteKitSpec() resourcekit.Spec[siteKitModel, ui.Site] {
	return resourcekit.Spec[siteKitModel, ui.Site]{
		TypeName: "site",
		Subject:  "Site",
		IDWire:   "_id",
		New:      func() *ui.Site { return &ui.Site{} },
		ID:       func(m *siteKitModel) *types.String { return &m.ID },
		Site:     func(m *siteKitModel) *types.String { return &m.site },
		Timeouts: func(m *siteKitModel) *timeouts.Value { return &m.Timeouts },
		// Name is what opts the surface into import by a human handle:
		// "name=<site-name>" or any handle that isn't a 24-hex id lands here,
		// and the post-import read resolves it through Backend.ReadByName.
		Name: func(m *siteKitModel) *types.String { return &m.Name },
		Fields: resourcekit.Override(siteGenFields(), []resourcekit.Field[siteKitModel, ui.Site]{
			// The controller derives the name (the URL slug) at creation and
			// it never changes, so the resource only reads it.
			resourcekit.ReadOnly[siteKitModel, ui.Site](
				resourcekit.StringField[siteKitModel, ui.Site]{
					Wire:  "name",
					Model: func(m *siteKitModel) *types.String { return &m.Name },
					SDK:   func(s *ui.Site) **string { return &s.Name },
					Elide: resourcekit.KeepZero,
				}),
			resourcekit.Extend(resourcekit.Patched(
				resourcekit.StringField[siteKitModel, ui.Site]{
					Wire:  "desc",
					Model: func(m *siteKitModel) *types.String { return &m.Description },
					SDK:   func(s *ui.Site) **string { return &s.Description },
					Elide: resourcekit.KeepZero,
				}, func(p *sitePatch) *ui.Opt[string] { return &p.Description }),
				func(_ context.Context, c resourcekit.Change[siteKitModel], p *sitePatch) diag.Diagnostics {
					p.name = c.Next.Name.ValueString()
					return nil
				}, nil),
		}),
		Patch: sitePatchBackend(nil),
		// Seeded here as well as in siteKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Site]{
			GetID: func(s *ui.Site) string { return s.ID },
		},
	}
}

func siteKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_site.SiteResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

// sitePatchBackend creates a site from its description, all add-site takes,
// and writes the description of an existing one.
func sitePatchBackend(client *ui.ApiClient) resourcekit.Patcher[siteKitModel, ui.Site] {
	return resourcekit.PatchBackend[siteKitModel, ui.Site, sitePatch]{
		Create: func(ctx context.Context, _ string, _ resourcekit.Change[siteKitModel], p *sitePatch) (*ui.Site, error) {
			description, _ := p.Description.Get()
			sites, err := client.CreateSite(ctx, description)
			if err != nil {
				return nil, err
			}
			if len(sites) == 0 {
				return nil, fmt.Errorf("no site returned from CreateSite call")
			}
			return &sites[0], nil
		},
		Patch: func(ctx context.Context, _, _ string, p *sitePatch) (*ui.Site, error) {
			return client.PatchSite(ctx, p.name, &p.SitePatch)
		},
	}
}

// siteKitBackend adapts the SDK's global site calls to the kit's site-scoped
// closure shapes. Every closure ignores the site argument: sites are not
// scoped by a site.
func siteKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Site] {
	return resourcekit.Backend[ui.Site]{
		Read: func(ctx context.Context, _, id string) (*ui.Site, error) {
			return client.GetSite(ctx, id)
		},
		ReadByName: func(ctx context.Context, _, name string) (*ui.Site, error) {
			sites, err := client.ListSites(ctx)
			if err != nil {
				return nil, err
			}
			return onlyNamed(sites, "Site", "sites", name,
				func(s *ui.Site) *string { return s.Name }, func(s *ui.Site) string { return s.ID })
		},
		Delete: func(ctx context.Context, _, id string) error {
			_, err := client.DeleteSite(ctx, id)
			return err
		},
		List: func(ctx context.Context, _ string) ([]ui.Site, error) {
			return client.ListSites(ctx)
		},
		GetID: func(s *ui.Site) string { return s.ID },
	}
}
