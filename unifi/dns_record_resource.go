package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type dnsRecordKitResource struct {
	resourcekit.Resource[dnsRecordKitModel, ui.DNSRecord]
}

var (
	_ resource.Resource                 = &dnsRecordKitResource{}
	_ resource.ResourceWithImportState  = &dnsRecordKitResource{}
	_ resource.ResourceWithIdentity     = &dnsRecordKitResource{}
	_ resource.ResourceWithUpgradeState = &dnsRecordKitResource{}
	_ list.ListResource                 = &dnsRecordKitResource{}
	_ list.ListResourceWithConfigure    = &dnsRecordKitResource{}
)

func newDNSRecordKitResource() *dnsRecordKitResource {
	r := &dnsRecordKitResource{}
	r.Spec = dnsRecordKitSpec()
	r.SchemaSpec = dnsRecordKitSchema()
	r.ListSurface = dnsRecordKitList()
	return r
}

func NewDNSRecordFrameworkResource() resource.Resource { return newDNSRecordKitResource() }

func NewDNSRecordListResource() list.ListResource { return newDNSRecordKitResource() }

// Configure binds the descriptor to the provider's client.
func (r *dnsRecordKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = dnsRecordKitBackend(client.ApiClient)
	r.Spec.Patch = dnsRecordPatchBackend(client.ApiClient)
	r.Spec.Rehome = dnsRecordRehome(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
