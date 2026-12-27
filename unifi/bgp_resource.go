package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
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
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
