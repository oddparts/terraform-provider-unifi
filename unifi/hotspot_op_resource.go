package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type hotspotOpKitResource struct {
	resourcekit.Resource[hotspotOpKitModel, ui.HotspotOp]
}

var (
	_ resource.Resource                = &hotspotOpKitResource{}
	_ resource.ResourceWithImportState = &hotspotOpKitResource{}
	_ resource.ResourceWithIdentity    = &hotspotOpKitResource{}
	_ list.ListResource                = &hotspotOpKitResource{}
	_ list.ListResourceWithConfigure   = &hotspotOpKitResource{}
)

func newHotspotOpKitResource() *hotspotOpKitResource {
	r := &hotspotOpKitResource{}
	r.Spec = hotspotOpKitSpec()
	r.SchemaSpec = hotspotOpKitSchema()
	r.ListSurface = hotspotOpKitList()
	return r
}

func NewHotspotOpResource() resource.Resource { return newHotspotOpKitResource() }

func NewHotspotOpListResource() list.ListResource { return newHotspotOpKitResource() }

func (r *hotspotOpKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = hotspotOpKitBackend(client.ApiClient)
	r.Spec.Patch = hotspotOpPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
