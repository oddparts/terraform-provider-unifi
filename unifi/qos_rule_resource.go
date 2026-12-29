package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

type qosRuleKitResource struct {
	resourcekit.Resource[qosRuleKitModel, ui.QOSRule]
}

var (
	_ resource.Resource                     = &qosRuleKitResource{}
	_ resource.ResourceWithImportState      = &qosRuleKitResource{}
	_ resource.ResourceWithIdentity         = &qosRuleKitResource{}
	_ resource.ResourceWithConfigValidators = &qosRuleKitResource{}
	_ list.ListResource                     = &qosRuleKitResource{}
	_ list.ListResourceWithConfigure        = &qosRuleKitResource{}
)

func newQosRuleKitResource() *qosRuleKitResource {
	r := &qosRuleKitResource{}
	r.Spec = qosRuleKitSpec()
	r.SchemaSpec = qosRuleKitSchema()
	r.ListSurface = qosRuleKitList()
	return r
}

func NewQosRuleResource() resource.Resource { return newQosRuleKitResource() }

func NewQosRuleListResource() list.ListResource { return newQosRuleKitResource() }

func (r *qosRuleKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = qosRuleKitBackend(client.ApiClient)
	r.Spec.Patch = qosRulePatchBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}

func (r *qosRuleKitResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{qosRuleConfigValidator{}}
}

// qosRuleConfigValidator refuses at plan time what the controller refuses
// (api.err.InvalidQosRuleObjective and its EMPTY_, MISSING_ and CONFLICTING_
// source and destination errors), and members it would drop.
type qosRuleConfigValidator struct{}

func (qosRuleConfigValidator) Description(context.Context) string {
	return "the limits must fit the objective, and source and destination their matching_target"
}

func (v qosRuleConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (qosRuleConfigValidator) ValidateResource(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var objective types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("objective"), &objective)...)
	for _, name := range []string{"download_limit_kbps", "upload_limit_kbps"} {
		var limit types.Int64
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &limit)...)
		if objective.ValueString() == "PRIORITIZE" && !limit.IsNull() && !limit.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Limit On A Priority Rule",
				name+" is not allowed when objective is PRIORITIZE. Use LIMIT_AND_PRIORITIZE to do both.")
		}
	}

	var source, destination types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("source"), &source)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("destination"), &destination)...)
	checkMatchMembers(path.Root("source"), source, "matching_target", map[string][]string{
		"CLIENT":  {"client_macs"},
		"NETWORK": {"network_ids"},
	}, &resp.Diagnostics)
	checkMatchMembers(path.Root("destination"), destination, "matching_target", map[string][]string{
		"APP":          {"app_ids"},
		"APP_CATEGORY": {"app_category_ids"},
		"IID":          {"iid"},
		"IP":           {"ips", "ip_group_id"},
		"REGION":       {"regions"},
		"WEB":          {"web_domains", "web_group_id"},
	}, &resp.Diagnostics)
	members := destination.Attributes()
	if isSet(members["port"]) && isSet(members["port_group_id"]) {
		resp.Diagnostics.AddAttributeError(path.Root("destination").AtName("port_group_id"),
			"Conflicting Ports", "Set port or port_group_id, not both.")
	}
}
