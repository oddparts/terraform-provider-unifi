package unifi

// The account's VLAN is derived: when vlan is unset and network_id is, the
// account inherits that network's VLAN via a controller lookup in the patch
// backend (in radius_user_resource.go).

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_radius_user "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_radius_user"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

func radiusUserKitSpec() resourcekit.Spec[radiusUserKitModel, ui.Account] {
	return resourcekit.Spec[radiusUserKitModel, ui.Account]{
		Patch:    radiusUserPatchBackend(nil),
		TypeName: "radius_user",
		Subject:  "RADIUS User",
		New:      func() *ui.Account { return &ui.Account{} },
		ID:       func(m *radiusUserKitModel) *types.String { return &m.ID },
		Site:     func(m *radiusUserKitModel) *types.String { return &m.Site },
		Timeouts: func(m *radiusUserKitModel) *timeouts.Value { return &m.Timeouts },

		Fields: resourcekit.Override(radiusUserGenFields(), []resourcekit.Field[radiusUserKitModel, ui.Account]{
			// OmitZero: Optional+Computed with UseStateForUnknown and no
			// schema default -- the dtim_6e shape exactly (R2-C Task 10b):
			// an unset plan value is genuinely Unknown on create, and
			// ValueInt64Pointer() would force-emit the zero the controller's
			// own pattern rejects.
			resourcekit.Patched(resourcekit.Int64PtrField[radiusUserKitModel, ui.Account]{
				Wire:  "vlan",
				Model: func(m *radiusUserKitModel) *types.Int64 { return &m.VLAN },
				SDK:   func(s *ui.Account) **int64 { return &s.VLAN },
				Elide: resourcekit.KeepZero, OmitZero: true,
			}, func(p *ui.AccountPatch) *ui.Opt[int64] { return &p.VLAN }),
		}),
		// Seeded here as well as in radiusUserKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.Account]{
			GetID: func(s *ui.Account) string { return s.ID },
			SetID: func(s *ui.Account, id string) { s.ID = id },
		},
	}
}

func radiusUserKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_radius_user.RadiusUserResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         2,
		IdentityVersion: 3,
		Rewrite:         liftGroups("tunnel"),
	}
}

func radiusUserKitList() resourcekit.ListSpec[ui.Account] {
	return resourcekit.ListSpec[ui.Account]{
		ConfigSchema: resourcekit.ListSchema("RADIUS users", []string{"name"}),
		DisplayName: func(s *ui.Account) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.Account) string{
			"name": func(s *ui.Account) string { return util.OrZero(s.Name) },
		},
	}
}

func radiusUserKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.Account] {
	return resourcekit.Backend[ui.Account]{
		Read: func(ctx context.Context, site, id string) (*ui.Account, error) {
			return client.GetAccount(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteAccount(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.Account, error) {
			return client.ListAccount(ctx, site)
		},
		GetID: func(s *ui.Account) string { return s.ID },
		SetID: func(s *ui.Account, id string) { s.ID = id },
	}
}
