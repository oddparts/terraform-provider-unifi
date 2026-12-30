package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

type dynamicDNSKitResource struct {
	resourcekit.Resource[dynamicDnsKitModel, ui.DynamicDNS]
}

var (
	_ resource.Resource                = &dynamicDNSKitResource{}
	_ resource.ResourceWithImportState = &dynamicDNSKitResource{}
	_ resource.ResourceWithIdentity    = &dynamicDNSKitResource{}
	_ list.ListResource                = &dynamicDNSKitResource{}
	_ list.ListResourceWithConfigure   = &dynamicDNSKitResource{}
)

func newDynamicDNSKitResource() *dynamicDNSKitResource {
	r := &dynamicDNSKitResource{}
	r.Spec = dynamicDNSKitSpec()
	r.SchemaSpec = dynamicDNSKitSchema()
	r.ListSurface = dynamicDNSKitList()
	return r
}

func NewDynamicDNSResource() resource.Resource { return newDynamicDNSKitResource() }

func NewDynamicDNSListResource() list.ListResource { return newDynamicDNSKitResource() }

func (r *dynamicDNSKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = dynamicDNSKitBackend(client.ApiClient)
	r.Spec.Patch = dynamicDNSPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
