package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type wlanGroupKitResource struct {
	resourcekit.Resource[wlanGroupKitModel, ui.WLANGroup]
}

var (
	_ resource.Resource                = &wlanGroupKitResource{}
	_ resource.ResourceWithImportState = &wlanGroupKitResource{}
	_ resource.ResourceWithIdentity    = &wlanGroupKitResource{}
	_ list.ListResource                = &wlanGroupKitResource{}
	_ list.ListResourceWithConfigure   = &wlanGroupKitResource{}
)

func newWLANGroupKitResource() *wlanGroupKitResource {
	r := &wlanGroupKitResource{}
	r.Spec = wlanGroupKitSpec()
	r.SchemaSpec = wlanGroupKitSchema()
	r.ListSurface = wlanGroupKitList()
	return r
}

func NewWLANGroupResource() resource.Resource { return newWLANGroupKitResource() }

func NewWLANGroupListResource() list.ListResource { return newWLANGroupKitResource() }

func (r *wlanGroupKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = wlanGroupKitBackend(client.ApiClient)
	r.Spec.Patch = wlanGroupPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
