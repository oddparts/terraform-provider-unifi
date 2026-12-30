package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

type bgpKitResource struct {
	resourcekit.Resource[bgpKitModel, ui.BGPConfig]
}

var (
	_ resource.Resource                = &bgpKitResource{}
	_ resource.ResourceWithImportState = &bgpKitResource{}
	_ resource.ResourceWithIdentity    = &bgpKitResource{}
)

func newBGPKitResource() *bgpKitResource {
	r := &bgpKitResource{}
	r.Spec = bgpKitSpec()
	r.SchemaSpec = bgpKitSchema()
	return r
}

func NewBGPResource() resource.Resource { return newBGPKitResource() }

func (r *bgpKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = bgpKitBackend(client.ApiClient)
	r.Spec.Patch = bgpPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

// ImportState refuses an id that is not the site's: the controller reads the
// configuration by site, so any id would find it.
func (r *bgpKitResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	r.Resource.ImportState(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		return
	}
	var model bgpKitModel
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("site"), &model.Site)...)
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("id"), &model.ID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	site, id := r.Site(&model), model.ID.ValueString()
	held, err := r.Spec.Backend.Read(ctx, site, id)
	if err != nil || held.ID == id {
		return // the read that follows reports a configuration that is missing
	}
	resp.Diagnostics.AddError("Wrong BGP Configuration ID", fmt.Sprintf(
		"The BGP configuration of site %q has the ID %s, not %s. To import another site's, put the name of "+
			"that site and a colon before the ID.", site, held.ID, id))
}
