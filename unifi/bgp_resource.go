package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type bgpKitResource struct {
	resourcekit.Resource[bgpKitModel, ui.BGPConfig]
}

var (
	_ resource.Resource                = &bgpKitResource{}
	_ resource.ResourceWithImportState = &bgpKitResource{}
	_ resource.ResourceWithIdentity    = &bgpKitResource{}
)

func newBGPKitResource() *bgpKitResource {
	r := &bgpKitResource{}
	r.Spec = bgpKitSpec()
	r.SchemaSpec = bgpKitSchema()
	return r
}

func NewBGPResource() resource.Resource { return newBGPKitResource() }

func (r *bgpKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = bgpKitBackend(client.ApiClient)
	r.Spec.Patch = bgpPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
