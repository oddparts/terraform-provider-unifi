package unifi

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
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
	_ resource.ResourceWithModifyPlan   = &radiusProfileKitResource{}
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

// ModifyPlan refuses to write a server without an address, as the controller
// does. Its default profile holds one, so an unchanged list passes.
func (r *radiusProfileKitResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	r.Resource.ModifyPlan(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return
	}
	for _, name := range []string{"auth_server", "acct_server"} {
		var held, planned types.List
		if !req.State.Raw.IsNull() {
			resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(name), &held)...)
		}
		resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(name), &planned)...)
		if planned.Equal(held) {
			continue
		}
		for i, element := range planned.Elements() {
			server, _ := element.(types.Object)
			if ip, ok := server.Attributes()["ip"].(types.String); ok && ip.IsNull() {
				resp.Diagnostics.AddAttributeError(path.Root(name).AtListIndex(i).AtName("ip"),
					"Missing Server Address", "The controller does not accept a RADIUS server without an address. Set `ip`.")
			}
		}
	}
}
