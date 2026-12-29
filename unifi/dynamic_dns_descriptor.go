package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_dynamic_dns "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dynamic_dns"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

func dynamicDNSKitSpec() resourcekit.Spec[dynamicDnsKitModel, ui.DynamicDNS] {
	return resourcekit.Spec[dynamicDnsKitModel, ui.DynamicDNS]{
		Patch:    dynamicDNSPatchBackend(nil),
		TypeName: "dynamic_dns",
		Subject:  "Dynamic DNS",
		IDWire:   "_id",
		New:      func() *ui.DynamicDNS { return &ui.DynamicDNS{} },
		ID:       func(m *dynamicDnsKitModel) *types.String { return &m.ID },
		Site:     func(m *dynamicDnsKitModel) *types.String { return &m.Site },
		Timeouts: func(m *dynamicDnsKitModel) *timeouts.Value { return &m.Timeouts },
		Fields:   dynamicDnsGenFields(),
		// Seeded here as well as in dynamicDNSKitBackend, because Configure
		// binds the real Backend and a unit test calling ToModel on an
		// unconfigured spec would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.DynamicDNS]{
			GetID: func(s *ui.DynamicDNS) string { return s.ID },
			SetID: func(s *ui.DynamicDNS, id string) { s.ID = id },
		},
	}
}

func dynamicDNSKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_dynamic_dns.DynamicDnsResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func dynamicDNSKitList() resourcekit.ListSpec[ui.DynamicDNS] {
	return resourcekit.ListSpec[ui.DynamicDNS]{
		ConfigSchema: resourcekit.ListSchema("dynamic DNS configurations", []string{"host_name", "service"}),
		DisplayName: func(s *ui.DynamicDNS) string {
			if util.OrZero(s.HostName) != "" {
				return util.OrZero(s.HostName)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.DynamicDNS) string{
			"host_name": func(s *ui.DynamicDNS) string { return util.OrZero(s.HostName) },
			"service":   func(s *ui.DynamicDNS) string { return util.OrZero(s.Service) },
		},
	}
}

func dynamicDNSKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.DynamicDNS] {
	return resourcekit.Backend[ui.DynamicDNS]{
		Read: func(ctx context.Context, site, id string) (*ui.DynamicDNS, error) {
			return client.GetDynamicDNS(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteDynamicDNS(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.DynamicDNS, error) {
			return client.ListDynamicDNS(ctx, site)
		},
		GetID: func(s *ui.DynamicDNS) string { return s.ID },
		SetID: func(s *ui.DynamicDNS, id string) { s.ID = id },
	}
}

func dynamicDNSPatchBackend(client *ui.ApiClient) resourcekit.Patcher[dynamicDnsKitModel, ui.DynamicDNS] {
	return resourcekit.PatchBackend[dynamicDnsKitModel, ui.DynamicDNS, ui.DynamicDNSPatch]{
		Create: resourcekit.CreateFrom[dynamicDnsKitModel, ui.DynamicDNS, ui.DynamicDNSPatch](client.CreateDynamicDNS),
		Patch:  client.PatchDynamicDNS,
	}
}
