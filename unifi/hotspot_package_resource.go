package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type hotspotPackageKitResource struct {
	resourcekit.Resource[hotspotPackageKitModel, ui.HotspotPackage]
}

var (
	_ resource.Resource                = &hotspotPackageKitResource{}
	_ resource.ResourceWithImportState = &hotspotPackageKitResource{}
	_ resource.ResourceWithIdentity    = &hotspotPackageKitResource{}
	_ list.ListResource                = &hotspotPackageKitResource{}
	_ list.ListResourceWithConfigure   = &hotspotPackageKitResource{}
)

func newHotspotPackageKitResource() *hotspotPackageKitResource {
	r := &hotspotPackageKitResource{}
	r.Spec = hotspotPackageKitSpec()
	r.SchemaSpec = hotspotPackageKitSchema()
	r.ListSurface = hotspotPackageKitList()
	return r
}

// NewHotspotPackageResource is the provider registration entry point for
// unifi_hotspot_package.
func NewHotspotPackageResource() resource.Resource { return newHotspotPackageKitResource() }

// NewHotspotPackageListResource lists unifi_hotspot_package objects.
func NewHotspotPackageListResource() list.ListResource { return newHotspotPackageKitResource() }

func (r *hotspotPackageKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = hotspotPackageKitBackend(client.ApiClient)
	r.Spec.Patch = hotspotPackagePatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
