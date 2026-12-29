package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type ospfRouterKitResource struct {
	resourcekit.Resource[ospfRouterKitModel, ui.OSPFRouter]
}

var (
	_ resource.Resource                = &ospfRouterKitResource{}
	_ resource.ResourceWithImportState = &ospfRouterKitResource{}
	_ resource.ResourceWithIdentity    = &ospfRouterKitResource{}
	_ list.ListResource                = &ospfRouterKitResource{}
	_ list.ListResourceWithConfigure   = &ospfRouterKitResource{}
)

func newOspfRouterKitResource() *ospfRouterKitResource {
	r := &ospfRouterKitResource{}
	r.Spec = ospfRouterKitSpec()
	r.SchemaSpec = ospfRouterKitSchema()
	r.ListSurface = ospfRouterKitList()
	return r
}

// NewOspfRouterResource is the provider registration entry point for
// unifi_ospf_router.
func NewOspfRouterResource() resource.Resource { return newOspfRouterKitResource() }

// NewOspfRouterListResource lists unifi_ospf_router objects.
func NewOspfRouterListResource() list.ListResource { return newOspfRouterKitResource() }

func (r *ospfRouterKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = ospfRouterKitBackend(client.ApiClient)
	r.Spec.Patch = ospfRouterPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
