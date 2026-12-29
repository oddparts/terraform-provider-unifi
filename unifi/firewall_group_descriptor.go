package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_firewall_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_group"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// firewallGroupKitSpec is the whole of what varies.
//
// All three fields are Required, so all three are KeepZero. members is the
// case that matters: `members = []` is legal configuration, so a Required
// attribute whose state goes null on an empty API response is an
// inconsistent-result-after-apply waiting to happen, not a hypothetical.
//
// The masked update also closes a race the old read-modify-write style had:
// naming only the fields the plan set preserves server-managed fields by
// never sending them, rather than reading, overlaying and PUTting the whole
// object back (which could write a stale concurrent change).
func firewallGroupKitSpec() resourcekit.Spec[firewallGroupKitModel, ui.FirewallGroup] {
	return resourcekit.Spec[firewallGroupKitModel, ui.FirewallGroup]{
		Patch:    firewallGroupPatchBackend(nil),
		TypeName: "firewall_group",
		Subject:  "Firewall Group",
		New:      func() *ui.FirewallGroup { return &ui.FirewallGroup{} },
		ID:       func(m *firewallGroupKitModel) *types.String { return &m.ID },
		Site:     func(m *firewallGroupKitModel) *types.String { return &m.Site },
		Timeouts: func(m *firewallGroupKitModel) *timeouts.Value { return &m.Timeouts },
		Fields:   firewallGroupGenFields(),
	}
}

// firewallGroupKitSchema is the schema half. No version and no upgraders: this
// surface has never migrated its state shape.
func firewallGroupKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_firewall_group.FirewallGroupResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		IdentityVersion: 3,
	}
}

func firewallGroupKitList() resourcekit.ListSpec[ui.FirewallGroup] {
	return resourcekit.ListSpec[ui.FirewallGroup]{
		ConfigSchema: resourcekit.ListSchema("firewall groups", []string{"name", "type"}),
		DisplayName: func(s *ui.FirewallGroup) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.FirewallGroup) string{
			"name": func(s *ui.FirewallGroup) string { return util.OrZero(s.Name) },
			"type": func(s *ui.FirewallGroup) string { return util.OrZero(s.GroupType) },
		},
	}
}

func firewallGroupKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.FirewallGroup] {
	return resourcekit.Backend[ui.FirewallGroup]{
		Read: func(ctx context.Context, site, id string) (*ui.FirewallGroup, error) {
			return client.GetFirewallGroup(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteFirewallGroup(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.FirewallGroup, error) {
			return client.ListFirewallGroup(ctx, site)
		},
		GetID: func(s *ui.FirewallGroup) string { return s.ID },
		SetID: func(s *ui.FirewallGroup, id string) { s.ID = id },
	}
}

func firewallGroupPatchBackend(client *ui.ApiClient) resourcekit.Patcher[firewallGroupKitModel, ui.FirewallGroup] {
	return resourcekit.PatchBackend[firewallGroupKitModel, ui.FirewallGroup, ui.FirewallGroupPatch]{
		Create: resourcekit.CreateFrom[firewallGroupKitModel, ui.FirewallGroup, ui.FirewallGroupPatch](client.CreateFirewallGroup),
		Patch:  client.PatchFirewallGroup,
	}
}
