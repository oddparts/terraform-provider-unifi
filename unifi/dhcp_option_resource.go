package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type dhcpOptionKitResource struct {
	resourcekit.Resource[dhcpOptionKitModel, ui.DHCPOption]
}

var (
	_ resource.Resource                = &dhcpOptionKitResource{}
	_ resource.ResourceWithImportState = &dhcpOptionKitResource{}
	_ resource.ResourceWithIdentity    = &dhcpOptionKitResource{}
	_ list.ListResource                = &dhcpOptionKitResource{}
	_ list.ListResourceWithConfigure   = &dhcpOptionKitResource{}
)

func newDHCPOptionKitResource() *dhcpOptionKitResource {
	r := &dhcpOptionKitResource{}
	r.Spec = dhcpOptionKitSpec()
	r.SchemaSpec = dhcpOptionKitSchema()
	r.ListSurface = dhcpOptionKitList()
	return r
}

func NewDHCPOptionResource() resource.Resource { return newDHCPOptionKitResource() }

func NewDHCPOptionListResource() list.ListResource { return newDHCPOptionKitResource() }

func (r *dhcpOptionKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = dhcpOptionKitBackend(client.ApiClient)
	r.Spec.Patch = dhcpOptionPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
