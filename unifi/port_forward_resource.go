package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// The four nested models below stay in this package: they are the schema's
// shape, not the kit's — the descriptor's Encode/Decode and tests read them directly.

type portForwardResource struct {
	resourcekit.Resource[portForwardKitModel, ui.PortForward]
}

var (
	_ resource.Resource                = &portForwardResource{}
	_ resource.ResourceWithImportState = &portForwardResource{}
	_ resource.ResourceWithIdentity    = &portForwardResource{}
	_ list.ListResource                = &portForwardResource{}
	_ list.ListResourceWithConfigure   = &portForwardResource{}
)

func newPortForwardKitResource() *portForwardResource {
	r := &portForwardResource{}
	r.Spec = portForwardKitSpec()
	r.SchemaSpec = portForwardKitSchema()
	r.ListSurface = portForwardKitList()
	return r
}

func NewPortForwardResource() resource.Resource { return newPortForwardKitResource() }

func NewPortForwardListResource() list.ListResource { return newPortForwardKitResource() }

func (r *portForwardResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = portForwardKitBackend(client.ApiClient)
	r.Spec.Patch = portForwardPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
