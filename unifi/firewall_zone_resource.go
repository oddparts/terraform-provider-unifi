package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type firewallZoneKitResource struct {
	resourcekit.Resource[firewallZoneKitModel, ui.FirewallZone]
}

var (
	_ resource.Resource                = &firewallZoneKitResource{}
	_ resource.ResourceWithImportState = &firewallZoneKitResource{}
	_ resource.ResourceWithIdentity    = &firewallZoneKitResource{}
	_ list.ListResource                = &firewallZoneKitResource{}
	_ list.ListResourceWithConfigure   = &firewallZoneKitResource{}
)

func newFirewallZoneKitResource() *firewallZoneKitResource {
	r := &firewallZoneKitResource{}
	r.Spec = firewallZoneKitSpec()
	r.SchemaSpec = firewallZoneKitSchema()
	r.ListSurface = firewallZoneKitList()
	return r
}

// No plainDescriptions call here (unlike firewall_group): this surface's released
// schema already matches the generated markdown text, so adding the call would flip description_kind the wrong way.
func NewFirewallZoneResource() resource.Resource { return newFirewallZoneKitResource() }

func NewFirewallZoneListResource() list.ListResource { return newFirewallZoneKitResource() }

func (r *firewallZoneKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = firewallZoneKitBackend(client.ApiClient)
	r.Spec.Patch = firewallZonePatchBackend(client.ApiClient)
	r.Spec.Rehome = firewallZoneRehome(client.ApiClient, &client.movedZones)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
