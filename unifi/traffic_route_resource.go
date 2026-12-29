package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type trafficRouteKitResource struct {
	resourcekit.Resource[trafficRouteKitModel, ui.TrafficRoute]
}

var (
	_ resource.Resource                = &trafficRouteKitResource{}
	_ resource.ResourceWithImportState = &trafficRouteKitResource{}
	_ resource.ResourceWithIdentity    = &trafficRouteKitResource{}
	_ list.ListResource                = &trafficRouteKitResource{}
	_ list.ListResourceWithConfigure   = &trafficRouteKitResource{}
)

func newTrafficRouteKitResource() *trafficRouteKitResource {
	r := &trafficRouteKitResource{}
	r.Spec = trafficRouteKitSpec()
	r.SchemaSpec = trafficRouteKitSchema()
	r.ListSurface = trafficRouteKitList()
	return r
}

func NewTrafficRouteResource() resource.Resource { return newTrafficRouteKitResource() }

func NewTrafficRouteListResource() list.ListResource { return newTrafficRouteKitResource() }

func (r *trafficRouteKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = trafficRouteKitBackend(client.ApiClient)
	r.Spec.Patch = trafficRoutePatchBackend(client.ApiClient)
	// Prefetch is bound here, not in the spec, because it needs the client and
	// the spec is built before one exists (Backend, above, is bound the same way).
	r.Spec.Prefetch = trafficRoutePrefetchWANID(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
