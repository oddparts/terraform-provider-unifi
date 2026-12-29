package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type natKitResource struct {
	resourcekit.Resource[natKitModel, ui.Nat]
}

var (
	_ resource.Resource                = &natKitResource{}
	_ resource.ResourceWithImportState = &natKitResource{}
	_ resource.ResourceWithIdentity    = &natKitResource{}
	_ list.ListResource                = &natKitResource{}
	_ list.ListResourceWithConfigure   = &natKitResource{}
)

func newNatKitResource() *natKitResource {
	r := &natKitResource{}
	r.Spec = natKitSpec()
	r.SchemaSpec = natKitSchema()
	r.ListSurface = natKitList()
	return r
}

// NewNatResource is the provider registration entry point for unifi_nat.
func NewNatResource() resource.Resource { return newNatKitResource() }

// NewNatListResource lists unifi_nat objects.
func NewNatListResource() list.ListResource { return newNatKitResource() }

// natFilterModel is the shape of both source_filter and destination_filter,
// which the SDK carries as two identical-but-distinct structs. The
// controller-internal iid member is left unmodeled (omitted in the policy),
// and a write leaves the stored one alone.
type natFilterModel struct {
	Address             types.String `tfsdk:"address"`
	AddressMatchingType types.String `tfsdk:"address_matching_type"`
	FilterType          types.String `tfsdk:"filter_type"`
	FirewallGroupIDs    types.List   `tfsdk:"firewall_group_ids"`
	InvertAddress       types.Bool   `tfsdk:"invert_address"`
	InvertPort          types.Bool   `tfsdk:"invert_port"`
	NetworkConfID       types.String `tfsdk:"network_conf_id"`
	Port                types.String `tfsdk:"port"`
}

func (m natFilterModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"address":               types.StringType,
		"address_matching_type": types.StringType,
		"filter_type":           types.StringType,
		"firewall_group_ids":    types.ListType{ElemType: types.StringType},
		"invert_address":        types.BoolType,
		"invert_port":           types.BoolType,
		"network_conf_id":       types.StringType,
		"port":                  types.StringType,
	}
}

func (r *natKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = natKitBackend(client.ApiClient)
	r.Spec.Patch = natPatchBackend(client.ApiClient, natAllocatingCreate(natCreate(client.ApiClient), r.Spec.Backend.List,
		func() (natIndexPolicy, bool) { return natRecordedIndexPolicy(client.Version()) },
		&client.natIndexLocks))
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
