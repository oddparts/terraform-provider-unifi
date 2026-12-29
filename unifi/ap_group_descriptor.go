package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_ap_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_ap_group"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/planmodifiers"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

func apGroupKitSpec() resourcekit.Spec[apGroupKitModel, ui.APGroup] {
	return resourcekit.Spec[apGroupKitModel, ui.APGroup]{
		TypeName: "ap_group",
		Subject:  "AP Group",
		New:      func() *ui.APGroup { return &ui.APGroup{} },
		ID:       func(m *apGroupKitModel) *types.String { return &m.ID },
		Site:     func(m *apGroupKitModel) *types.String { return &m.Site },
		Timeouts: func(m *apGroupKitModel) *timeouts.Value { return &m.Timeouts },

		// Nothing declares for_wlanconf, and that is the whole of the fix: the
		// mask is derived from the list below, so a field absent from it has
		// no wire name and cannot be sent.
		Fields: resourcekit.Override(apGroupGenFields(), []resourcekit.Field[apGroupKitModel, ui.APGroup]{
			resourcekit.Extend(resourcekit.PatchedSlice(resourcekit.StringSetField[apGroupKitModel, ui.APGroup]{
				Wire:  "device_macs",
				Model: func(m *apGroupKitModel) *types.Set { return &m.DeviceMacs },
				SDK:   func(s *ui.APGroup) *[]string { return &s.DeviceMacs },
				// The schema types the elements as MAC addresses, so the set
				// built on the read path has to as well or the value does not
				// fit the schema.
				ElementType: hwtypes.MACAddressType{},
				// The element type alone isn't enough: MACAddressType gives each
				// element semantic equality, but a Set identifies members by
				// string value, so that never reaches the set. Overwriting a
				// practitioner's "AA-BB-.." with the controller's "aa:bb:.."
				// would leave an unsettleable diff.
				KeepPrior: planmodifiers.MACSetsEqual,
				// Optional and Computed, so an empty membership is a value the
				// practitioner may have asked for rather than an absence. The
				// controller accepts a group with no members.
				Elide: resourcekit.KeepZero,
			}, func(p *ui.APGroupPatch) *ui.OptSlice[string] { return &p.DeviceMacs }), apGroupCleanMACs, nil),
		}),

		// Seeded here as well as in apGroupKitBackend, because Configure binds
		// the real Backend and a unit test calling ToModel on an unconfigured
		// spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.APGroup]{
			GetID: func(s *ui.APGroup) string { return s.ID },
			SetID: func(s *ui.APGroup, id string) { s.ID = id },
		},
		Patch: apGroupPatchBackend(nil),
	}
}

// apGroupCleanMACs writes MACs as the controller stores them, lowercase and
// colon-separated, so that its answer matches what was sent.
func apGroupCleanMACs(
	_ context.Context, _ resourcekit.Change[apGroupKitModel], p *ui.APGroupPatch,
) diag.Diagnostics {
	if macs, ok := p.DeviceMacs.Get(); ok {
		for i, mac := range macs {
			macs[i] = cleanMAC(mac)
		}
	}
	return nil
}

func apGroupKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_ap_group.ApGroupResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

func apGroupKitList() resourcekit.ListSpec[ui.APGroup] {
	return resourcekit.ListSpec[ui.APGroup]{
		ConfigSchema: resourcekit.ListSchema("AP groups", []string{"name"}),
		DisplayName: func(s *ui.APGroup) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.APGroup) string{
			"name": func(s *ui.APGroup) string { return util.OrZero(s.Name) },
		},
	}
}

func apGroupKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.APGroup] {
	return resourcekit.Backend[ui.APGroup]{
		Read: func(ctx context.Context, site, id string) (*ui.APGroup, error) {
			return client.GetAPGroup(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteAPGroup(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.APGroup, error) {
			return client.ListAPGroup(ctx, site)
		},
		GetID: func(s *ui.APGroup) string { return s.ID },
		SetID: func(s *ui.APGroup, id string) { s.ID = id },
	}
}

func apGroupPatchBackend(client *ui.ApiClient) resourcekit.Patcher[apGroupKitModel, ui.APGroup] {
	return resourcekit.PatchBackend[apGroupKitModel, ui.APGroup, ui.APGroupPatch]{
		Create: resourcekit.CreateFrom[apGroupKitModel, ui.APGroup, ui.APGroupPatch](client.CreateAPGroup),
		Patch:  client.PatchAPGroup,
	}
}
