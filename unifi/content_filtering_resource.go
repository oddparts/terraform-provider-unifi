package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type contentFilteringKitResource struct {
	resourcekit.Resource[contentFilteringKitModel, ui.ContentFiltering]
}

var (
	_ resource.Resource                = &contentFilteringKitResource{}
	_ resource.ResourceWithImportState = &contentFilteringKitResource{}
	_ resource.ResourceWithIdentity    = &contentFilteringKitResource{}
)

func newContentFilteringKitResource() *contentFilteringKitResource {
	r := &contentFilteringKitResource{}
	r.Spec = contentFilteringKitSpec()
	r.SchemaSpec = contentFilteringKitSchema()
	return r
}

// NewContentFilteringResource is the provider registration entry point for
// unifi_content_filtering.
func NewContentFilteringResource() resource.Resource { return newContentFilteringKitResource() }

func (r *contentFilteringKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = contentFilteringKitBackend(client.ApiClient)
	r.Spec.Patch = contentFilteringPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
