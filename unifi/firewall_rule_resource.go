package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type firewallRuleKitResource struct {
	resourcekit.Resource[firewallRuleKitModel, ui.FirewallRule]
}

var (
	_ resource.Resource                = &firewallRuleKitResource{}
	_ resource.ResourceWithImportState = &firewallRuleKitResource{}
	_ resource.ResourceWithIdentity    = &firewallRuleKitResource{}
	_ list.ListResource                = &firewallRuleKitResource{}
	_ list.ListResourceWithConfigure   = &firewallRuleKitResource{}
)

func newFirewallRuleKitResource() *firewallRuleKitResource {
	r := &firewallRuleKitResource{}
	r.Spec = firewallRuleKitSpec()
	r.SchemaSpec = firewallRuleKitSchema()
	r.ListSurface = firewallRuleKitList()
	return r
}

func NewFirewallRuleResource() resource.Resource { return newFirewallRuleKitResource() }

func NewFirewallRuleListResource() list.ListResource { return newFirewallRuleKitResource() }

func (r *firewallRuleKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = firewallRuleKitBackend(client.ApiClient)
	r.Spec.Patch = firewallRulePatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
