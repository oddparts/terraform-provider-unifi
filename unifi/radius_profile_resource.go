package unifi

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

type radiusProfileKitResource struct {
	resourcekit.Resource[radiusProfileKitModel, ui.RADIUSProfile]
}

var (
	_ resource.Resource                 = &radiusProfileKitResource{}
	_ resource.ResourceWithImportState  = &radiusProfileKitResource{}
	_ resource.ResourceWithIdentity     = &radiusProfileKitResource{}
	_ resource.ResourceWithUpgradeState = &radiusProfileKitResource{}
	_ list.ListResource                 = &radiusProfileKitResource{}
	_ list.ListResourceWithConfigure    = &radiusProfileKitResource{}
)

func newRadiusProfileKitResource() *radiusProfileKitResource {
	r := &radiusProfileKitResource{}
	r.Spec = radiusProfileKitSpec()
	r.SchemaSpec = radiusProfileKitSchema()
	r.ListSurface = radiusProfileKitList()
	return r
}

func NewRadiusProfileResource() resource.Resource { return newRadiusProfileKitResource() }

func NewRadiusProfileListResource() list.ListResource { return newRadiusProfileKitResource() }

// UpgradeState migrates v0 state (interim_update_interval stored as integer
// seconds) to v1 (a GoDuration string).
func (r *radiusProfileKitResource) UpgradeState(
	ctx context.Context,
) map[int64]resource.StateUpgrader {
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	schemaType := schemaResp.Schema.Type().TerraformType(ctx)

	return resourcekit.StateUpgraders(ctx, schemaResp.Schema, map[int64]resource.StateUpgrader{
		0: {
			StateUpgrader: func(
				ctx context.Context,
				req resource.UpgradeStateRequest,
				resp *resource.UpgradeStateResponse,
			) {
				if req.RawState == nil {
					return
				}
				dv, err := util.UpgradeDurationRawState(
					schemaType,
					req.RawState.JSON,
					func(state map[string]any) {
						util.SetDurationField(state, "interim_update_interval", time.Second)
					},
				)
				if err != nil {
					resp.Diagnostics.AddError("Failed to upgrade RADIUS profile state", resourcekit.DiagErrorText(err))
					return
				}
				resp.DynamicValue = dv
			},
		},
	}, liftGroups("interim_update", "vlan"))
}

func (r *radiusProfileKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = radiusProfileKitBackend(client.ApiClient)
	r.Spec.Patch = radiusProfilePatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
