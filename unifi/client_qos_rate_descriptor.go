package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_client_qos_rate "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_client_qos_rate"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// clientQosRateKitSpec is the whole of what varies. Elide is derived, not
// chosen: name is Required so its zero must survive, and the two rate fields
// are Optional+Computed so they're also KeepZero -- a practitioner may set an
// explicit zero, and nulling it would make state disagree with config.
// ElideProblems enforces that pairing.
//
// The rates are Int64Ptr because the SDK declares them *int64.
func clientQosRateKitSpec() resourcekit.Spec[clientQosRateKitModel, ui.ClientGroup] {
	return resourcekit.Spec[clientQosRateKitModel, ui.ClientGroup]{
		Patch:    clientQosRatePatchBackend(nil),
		TypeName: "client_qos_rate",
		Subject:  "Client QOS Rate",
		New:      func() *ui.ClientGroup { return &ui.ClientGroup{} },
		ID:       func(m *clientQosRateKitModel) *types.String { return &m.ID },
		Site:     func(m *clientQosRateKitModel) *types.String { return &m.Site },
		Timeouts: func(m *clientQosRateKitModel) *timeouts.Value { return &m.Timeouts },
		Fields:   clientQosRateGenFields(),
	}
}

// clientQosRateKitSchema is the schema half. No version and no upgraders, and
// the absence is the point: this surface has never changed its state shape, so
// declaring version 0 is the honest value rather than an omission.
func clientQosRateKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_client_qos_rate.ClientQosRateResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         2,
		IdentityVersion: 3,
		Rewrite:         liftGroups("qos_rate"),
	}
}

// clientQosRateKitList is the list surface: one filter and a display name.
func clientQosRateKitList() resourcekit.ListSpec[ui.ClientGroup] {
	return resourcekit.ListSpec[ui.ClientGroup]{
		ConfigSchema: resourcekit.ListSchema("client QOS rates", []string{"name"}),
		// Prefer the name, fall back to the id -- a group with no name is not
		// a state the controller should produce, and an empty display name
		// would make the row unidentifiable.
		DisplayName: func(s *ui.ClientGroup) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.ClientGroup) string{
			"name": func(s *ui.ClientGroup) string { return util.OrZero(s.Name) },
		},
	}
}

// clientQosRateKitBackend binds the spec to a client. Separate from the spec so
// a test can build the descriptor with no provider configured, and so a wrong
// method name is a compile error rather than a runtime one.
func clientQosRateKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.ClientGroup] {
	return resourcekit.Backend[ui.ClientGroup]{
		Read: func(ctx context.Context, site, id string) (*ui.ClientGroup, error) {
			return client.GetClientGroup(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteClientGroup(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.ClientGroup, error) {
			return client.ListClientGroup(ctx, site)
		},
		GetID: func(s *ui.ClientGroup) string { return s.ID },
		SetID: func(s *ui.ClientGroup, id string) { s.ID = id },
	}
}

func clientQosRatePatchBackend(client *ui.ApiClient) resourcekit.Patcher[clientQosRateKitModel, ui.ClientGroup] {
	return resourcekit.PatchBackend[clientQosRateKitModel, ui.ClientGroup, ui.ClientGroupPatch]{
		Create: resourcekit.CreateFrom[clientQosRateKitModel, ui.ClientGroup, ui.ClientGroupPatch](client.CreateClientGroup),
		Patch:  client.PatchClientGroup,
	}
}
