package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type clientQosRateKitResource struct {
	resourcekit.Resource[clientQosRateKitModel, ui.ClientGroup]
}

var (
	_ resource.Resource                = &clientQosRateKitResource{}
	_ resource.ResourceWithImportState = &clientQosRateKitResource{}
	_ resource.ResourceWithIdentity    = &clientQosRateKitResource{}
	_ list.ListResource                = &clientQosRateKitResource{}
	_ list.ListResourceWithConfigure   = &clientQosRateKitResource{}
)

func newClientQosRateKitResource() *clientQosRateKitResource {
	r := &clientQosRateKitResource{}
	r.Spec = clientQosRateKitSpec()
	r.SchemaSpec = clientQosRateKitSchema()
	r.ListSurface = clientQosRateKitList()
	return r
}

// No version is set: this surface has never migrated its state shape, so it
// stays at 0 rather than claiming an upgrader (contrast dns_record's v1) that doesn't exist.
func NewClientQosRateResource() resource.Resource { return newClientQosRateKitResource() }

func NewClientQosRateListResource() list.ListResource { return newClientQosRateKitResource() }

// Configure binds the descriptor to the provider's client.
func (r *clientQosRateKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = clientQosRateKitBackend(client.ApiClient)
	r.Spec.Patch = clientQosRatePatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
