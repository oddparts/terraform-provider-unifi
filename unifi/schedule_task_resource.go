package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type scheduleTaskKitResource struct {
	resourcekit.Resource[scheduleTaskKitModel, ui.ScheduleTask]
}

var (
	_ resource.Resource                = &scheduleTaskKitResource{}
	_ resource.ResourceWithImportState = &scheduleTaskKitResource{}
	_ resource.ResourceWithIdentity    = &scheduleTaskKitResource{}
	_ list.ListResource                = &scheduleTaskKitResource{}
	_ list.ListResourceWithConfigure   = &scheduleTaskKitResource{}
)

func newScheduleTaskKitResource() *scheduleTaskKitResource {
	r := &scheduleTaskKitResource{}
	r.Spec = scheduleTaskKitSpec()
	r.SchemaSpec = scheduleTaskKitSchema()
	r.ListSurface = scheduleTaskKitList()
	return r
}

func NewScheduleTaskResource() resource.Resource { return newScheduleTaskKitResource() }

func NewScheduleTaskListResource() list.ListResource { return newScheduleTaskKitResource() }

func (r *scheduleTaskKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = scheduleTaskKitBackend(client.ApiClient)
	r.Spec.Patch = scheduleTaskPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
