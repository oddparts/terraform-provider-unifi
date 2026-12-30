package unifi

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

type trafficRouteKitResource struct {
	resourcekit.Resource[trafficRouteKitModel, ui.TrafficRoute]
}

var (
	_ resource.Resource                     = &trafficRouteKitResource{}
	_ resource.ResourceWithImportState      = &trafficRouteKitResource{}
	_ resource.ResourceWithIdentity         = &trafficRouteKitResource{}
	_ resource.ResourceWithConfigValidators = &trafficRouteKitResource{}
	_ list.ListResource                     = &trafficRouteKitResource{}
	_ list.ListResourceWithConfigure        = &trafficRouteKitResource{}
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

func (r *trafficRouteKitResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{trafficRouteRangeValidator{}}
}

type trafficRouteRangeValidator struct{}

func (trafficRouteRangeValidator) Description(context.Context) string {
	return "an address range of destination.ip has no ports"
}

func (v trafficRouteRangeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (trafficRouteRangeValidator) ValidateResource(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var ips types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("destination").AtName("ip"), &ips)...)
	for _, element := range ips.Elements() {
		var ip destinationIPModel
		object, ok := element.(types.Object)
		if !ok || object.IsUnknown() {
			continue
		}
		resp.Diagnostics.Append(object.As(ctx, &ip, basetypes.ObjectAsOptions{})...)
		if len(ip.Ports.Elements()) > 0 && strings.Contains(ip.Address.ValueString(), "-") {
			trafficRouteDestinationIPToAPI(ctx, &resp.Diagnostics, []destinationIPModel{ip})
		}
	}
}
