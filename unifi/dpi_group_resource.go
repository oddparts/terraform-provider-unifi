package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type dpiGroupKitResource struct {
	resourcekit.Resource[dpiGroupKitModel, ui.DpiGroup]
}

var (
	_ resource.Resource                = &dpiGroupKitResource{}
	_ resource.ResourceWithImportState = &dpiGroupKitResource{}
	_ resource.ResourceWithIdentity    = &dpiGroupKitResource{}
	_ list.ListResource                = &dpiGroupKitResource{}
	_ list.ListResourceWithConfigure   = &dpiGroupKitResource{}
)

func newDpiGroupKitResource() *dpiGroupKitResource {
	r := &dpiGroupKitResource{}
	r.Spec = dpiGroupKitSpec()
	r.SchemaSpec = dpiGroupKitSchema()
	r.ListSurface = dpiGroupKitList()
	return r
}

func NewDpiGroupResource() resource.Resource { return newDpiGroupKitResource() }

func NewDpiGroupListResource() list.ListResource { return newDpiGroupKitResource() }

func (r *dpiGroupKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = dpiGroupKitBackend(client.ApiClient)
	r.Spec.Patch = dpiGroupPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
