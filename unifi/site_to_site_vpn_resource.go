package unifi

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_site_to_site_vpn "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_site_to_site_vpn"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

type siteToSiteVPNKitResource struct {
	resourcekit.Resource[siteToSiteVpnKitModel, ui.Network]
}

var (
	_ resource.Resource                     = &siteToSiteVPNKitResource{}
	_ resource.ResourceWithImportState      = &siteToSiteVPNKitResource{}
	_ resource.ResourceWithIdentity         = &siteToSiteVPNKitResource{}
	_ resource.ResourceWithUpgradeState     = &siteToSiteVPNKitResource{}
	_ resource.ResourceWithConfigValidators = &siteToSiteVPNKitResource{}
	_ resource.ResourceWithModifyPlan       = &siteToSiteVPNKitResource{}
	_ list.ListResource                     = &siteToSiteVPNKitResource{}
	_ list.ListResourceWithConfigure        = &siteToSiteVPNKitResource{}
)

func newSiteToSiteVPNKitResource() *siteToSiteVPNKitResource {
	r := &siteToSiteVPNKitResource{}
	r.Spec = siteToSiteVPNKitSpec()
	r.SchemaSpec = siteToSiteVPNKitSchema()
	r.ListSurface = siteToSiteVPNKitList()
	return r
}

func NewSiteToSiteVPNResource() resource.Resource { return newSiteToSiteVPNKitResource() }

func NewSiteToSiteVPNListResource() list.ListResource { return newSiteToSiteVPNKitResource() }

func (r *siteToSiteVPNKitResource) Schema(
	ctx context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = resource_site_to_site_vpn.SiteToSiteVpnResourceSchema(ctx)
	resp.Schema.Version = 3
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(
		ctx,
		timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	)
	// Grafted rather than generated: the policy does not declare it write-only,
	// so a generated version would drop the property that's its entire reason for existing.
	resp.Schema.Attributes["pre_shared_key_wo"] = schema.StringAttribute{
		MarkdownDescription: "Write-only equivalent of `pre_shared_key` (Terraform 1.11+). " +
			"Used at apply time but never written to state, so it can be sourced from " +
			"an ephemeral resource (e.g. a Vault secret). Mutually exclusive with " +
			"`pre_shared_key`; pair with `pre_shared_key_wo_version` to rotate it.",
		Optional:  true,
		Sensitive: true,
		WriteOnly: true,
		Validators: []validator.String{
			stringvalidator.ConflictsWith(path.MatchRoot("pre_shared_key")),
		},
	}
	resp.Schema.Attributes["pre_shared_key_wo_version"] = schema.Int64Attribute{
		MarkdownDescription: "Version counter for `pre_shared_key_wo`. Terraform cannot " +
			"compare a write-only value between applies, so a rotation has nothing " +
			"else to notice; increment this to trigger one.",
		Optional: true,
		Validators: []validator.Int64{
			int64validator.AtLeast(1),
			int64validator.AlsoRequires(path.MatchRoot("pre_shared_key_wo")),
		},
	}
}

func (r *siteToSiteVPNKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = siteToSiteVPNKitBackend(client.ApiClient)
	r.Spec.Patch = siteToSiteVPNPatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

// ModifyPlan leaves an unconfigured ESP cipher or hash open when the IKE one
// changes: the controller makes it follow.
func (r *siteToSiteVPNKitResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	r.Resource.ModifyPlan(ctx, req, resp)
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	for ike, esp := range map[string]string{"ike_encryption": "esp_encryption", "ike_hash": "esp_hash"} {
		var prior, planned, configured types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(ike), &prior)...)
		resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(ike), &planned)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(esp), &configured)...)
		if configured.IsNull() && !planned.Equal(prior) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(esp), types.StringUnknown())...)
		}
	}
}

func (r *siteToSiteVPNKitResource) ConfigValidators(
	_ context.Context,
) []resource.ConfigValidator {
	return []resource.ConfigValidator{&siteToSiteVPNRemoteSubnetsConfigValidator{}}
}

// siteToSiteVPNRemoteSubnetsConfigValidator requires remote_subnets to hold at
// least one subnet unless dynamic_routing is true (upstream #433): a
// dynamic-routing tunnel discovers subnets itself, so an empty list only
// makes sense there -- a static tunnel with no subnets configured would never
// route anything.
type siteToSiteVPNRemoteSubnetsConfigValidator struct{}

func (v *siteToSiteVPNRemoteSubnetsConfigValidator) Description(_ context.Context) string {
	return "remote_subnets must hold at least one subnet unless dynamic_routing is true"
}

func (v *siteToSiteVPNRemoteSubnetsConfigValidator) MarkdownDescription(
	ctx context.Context,
) string {
	return v.Description(ctx)
}

func (v *siteToSiteVPNRemoteSubnetsConfigValidator) ValidateResource(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var dynamicRouting types.Bool
	var remoteSubnets types.List
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("dynamic_routing"), &dynamicRouting)...)
	resp.Diagnostics.Append(
		req.Config.GetAttribute(ctx, path.Root("remote_subnets"), &remoteSubnets)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Unknown means an expression this validator can't resolve yet; skip
	// rather than guess.
	if dynamicRouting.IsUnknown() || dynamicRouting.ValueBool() {
		return
	}
	if remoteSubnets.IsUnknown() {
		return
	}
	if !remoteSubnets.IsNull() && len(remoteSubnets.Elements()) > 0 {
		return
	}
	resp.Diagnostics.AddError(
		"Missing remote_subnets",
		"remote_subnets must hold at least one subnet when dynamic_routing is "+
			"false. Set dynamic_routing = true to let the tunnel discover "+
			"subnets dynamically, or provide at least one CIDR in remote_subnets.",
	)
}

var _ resource.ConfigValidator = &siteToSiteVPNRemoteSubnetsConfigValidator{}

func (r *siteToSiteVPNKitResource) UpgradeState(
	ctx context.Context,
) map[int64]resource.StateUpgrader {
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	schemaType := schemaResp.Schema.Type().TerraformType(ctx)

	return resourcekit.StateUpgraders(ctx, schemaResp.Schema, map[int64]resource.StateUpgrader{
		0: {
			StateUpgrader: func(
				ctx context.Context,
				req resource.UpgradeStateRequest,
				resp *resource.UpgradeStateResponse,
			) {
				if req.RawState == nil {
					return
				}
				dv, err := util.UpgradeDurationRawState(
					schemaType,
					req.RawState.JSON,
					func(state map[string]any) {
						util.SetDurationField(state, "ike_lifetime", time.Second)
						util.SetDurationField(state, "esp_lifetime", time.Second)
					},
				)
				if err != nil {
					resp.Diagnostics.AddError(
						"Failed to upgrade site-to-site VPN state", resourcekit.DiagErrorText(err),
					)
					return
				}
				resp.DynamicValue = dv
			},
		},
	}, liftGroups("esp", "ike"))
}
