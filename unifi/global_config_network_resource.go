package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type globalConfigNetworkKitResource struct {
	resourcekit.Resource[globalConfigNetworkKitModel, ui.GlobalConfigNetwork]
}

var (
	_ resource.Resource                = &globalConfigNetworkKitResource{}
	_ resource.ResourceWithImportState = &globalConfigNetworkKitResource{}
	_ resource.ResourceWithIdentity    = &globalConfigNetworkKitResource{}
)

func newGlobalConfigNetworkKitResource() *globalConfigNetworkKitResource {
	r := &globalConfigNetworkKitResource{}
	r.Spec = globalConfigNetworkKitSpec()
	r.SchemaSpec = globalConfigNetworkKitSchema()
	return r
}

func NewGlobalConfigNetworkResource() resource.Resource { return newGlobalConfigNetworkKitResource() }

func (r *globalConfigNetworkKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = globalConfigNetworkKitBackend(client.ApiClient)
	r.Spec.Patch = globalConfigNetworkPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
