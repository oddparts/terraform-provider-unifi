package unifi

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type radiusUserKitResource struct {
	resourcekit.Resource[radiusUserKitModel, ui.Account]
}

var (
	_ resource.Resource                = &radiusUserKitResource{}
	_ resource.ResourceWithImportState = &radiusUserKitResource{}
	_ resource.ResourceWithIdentity    = &radiusUserKitResource{}
	_ list.ListResource                = &radiusUserKitResource{}
	_ list.ListResourceWithConfigure   = &radiusUserKitResource{}
)

func newRadiusUserKitResource() *radiusUserKitResource {
	r := &radiusUserKitResource{}
	r.Spec = radiusUserKitSpec()
	r.SchemaSpec = radiusUserKitSchema()
	r.ListSurface = radiusUserKitList()
	return r
}

func NewRadiusUserResource() resource.Resource { return newRadiusUserKitResource() }

func NewRadiusUserListResource() list.ListResource { return newRadiusUserKitResource() }

func (r *radiusUserKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = radiusUserKitBackend(client.ApiClient)
	r.Spec.Patch = radiusUserPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

// radiusUserPatchBackend derives the VLAN for a write that leaves it open: the
// controller stores none when it is only given networkconf_id.
func radiusUserPatchBackend(client *ui.ApiClient) resourcekit.Patcher[radiusUserKitModel, ui.Account] {
	create := resourcekit.CreateFrom[radiusUserKitModel, ui.Account, ui.AccountPatch](client.CreateAccount)
	derive := func(ctx context.Context, site string, p *ui.AccountPatch) (*int64, error) {
		network, ok := p.NetworkID.Get()
		if !ok {
			return nil, nil
		}
		return resolveRadiusUserVLAN(ctx, client, site, network)
	}
	return resourcekit.PatchBackend[radiusUserKitModel, ui.Account, ui.AccountPatch]{
		Create: func(
			ctx context.Context, site string, c resourcekit.Change[radiusUserKitModel], p *ui.AccountPatch,
		) (*ui.Account, error) {
			if p.VLAN.IsZero() {
				vlan, err := derive(ctx, site, p)
				if err != nil {
					return nil, err
				}
				if vlan != nil {
					p.VLAN = ui.Set(*vlan)
				}
			}
			return create(ctx, site, c, p)
		},
		Patch: func(ctx context.Context, site, id string, p *ui.AccountPatch) (*ui.Account, error) {
			if p.VLAN.IsZero() {
				vlan, err := derive(ctx, site, p)
				if err != nil {
					return nil, err
				}
				if vlan == nil {
					stored, err := client.GetAccount(ctx, site, id)
					if err != nil {
						return nil, err
					}
					// The controller refuses a null. Zero clears a VLAN on
					// Network 11 and fails the update on 10, which cannot.
					if stored.VLAN != nil && *stored.VLAN != 0 {
						vlan = new(int64)
					}
				}
				if vlan != nil {
					p.VLAN = ui.Set(*vlan)
				}
			}
			return client.PatchAccount(ctx, site, id, p)
		},
	}
}

// ModifyPlan leaves the VLAN open when the account moves to another network and
// none is configured, so that the new network's takes its place.
func (r *radiusUserKitResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	r.Resource.ModifyPlan(ctx, req, resp)
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var vlan types.Int64
	var prior, planned types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("vlan"), &vlan)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("network_id"), &prior)...)
	resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root("network_id"), &planned)...)
	moved := !planned.Equal(prior) && (planned.IsUnknown() || planned.ValueString() != "")
	if vlan.IsNull() && moved {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("vlan"), types.Int64Unknown())...)
	}
}

// resolveRadiusUserVLAN is the VLAN of the network the account names (#67).
func resolveRadiusUserVLAN(ctx context.Context, client *ui.ApiClient, site, networkID string) (*int64, error) {
	if networkID == "" {
		return nil, nil
	}
	network, err := client.GetNetwork(ctx, site, networkID)
	if err != nil {
		return nil, fmt.Errorf("look up network %s to derive the account VLAN: %w", networkID, err)
	}
	return network.VLAN, nil
}
