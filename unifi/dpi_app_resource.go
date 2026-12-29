package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type dpiAppKitResource struct {
	resourcekit.Resource[dpiAppKitModel, ui.DpiApp]
}

var (
	_ resource.Resource                = &dpiAppKitResource{}
	_ resource.ResourceWithImportState = &dpiAppKitResource{}
	_ resource.ResourceWithIdentity    = &dpiAppKitResource{}
	_ list.ListResource                = &dpiAppKitResource{}
	_ list.ListResourceWithConfigure   = &dpiAppKitResource{}
)

func newDpiAppKitResource() *dpiAppKitResource {
	r := &dpiAppKitResource{}
	r.Spec = dpiAppKitSpec()
	r.SchemaSpec = dpiAppKitSchema()
	r.ListSurface = dpiAppKitList()
	return r
}

func NewDpiAppResource() resource.Resource { return newDpiAppKitResource() }

func NewDpiAppListResource() list.ListResource { return newDpiAppKitResource() }

func (r *dpiAppKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = dpiAppKitBackend(client.ApiClient)
	r.Spec.Patch = dpiAppPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
