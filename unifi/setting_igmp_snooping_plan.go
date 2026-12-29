package unifi

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/quirks"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

var _ resource.ResourceWithModifyPlan = &settingResource{}

// ModifyPlan reports, at plan time, a section write the running release is
// measured to refuse. Only igmp_snooping has such a rule today.
func (r *settingResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	defer resourcekit.KeepPriorWhenUnchanged(req, resp)
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var config, prior types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("igmp_snooping"), &config)...)
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("igmp_snooping"), &prior)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(igmpSnoopingRequiredOnUpdate(r.client.Version(), config, prior)...)
}

// igmpSnoopingFactory is the querier a fresh site holds.
var igmpSnoopingFactory = map[string]string{"querier_mode": "PRIMARY_AND_FAILOVER", "primary_querier": ""}

// igmpSnoopingRequiredOnUpdate refuses a planned igmp_snooping write that
// enables a PRIMARY_AND_FAILOVER querier without naming the primary, where the
// controller refuses it. A field the configuration leaves unset is judged by
// its value in prior state, which is what the controller holds, or else by the
// factory default. A value not yet known at plan time is not judged.
func igmpSnoopingRequiredOnUpdate(version string, config, prior types.Object) diag.Diagnostics {
	var diags diag.Diagnostics
	if !settingSectionConfigured(config) || !quirks.For(version).IGMPPrimaryQuerierRequired {
		return diags
	}
	configured := config.Attributes()
	var stored map[string]attr.Value
	if settingSectionConfigured(prior) {
		stored = prior.Attributes()
	}
	is := func(field, want string) bool {
		if v, ok := configured[field]; ok && !v.IsNull() {
			return !v.IsUnknown() && igmpSnoopingWireText(v) == want
		}
		if v, ok := stored[field]; ok && !v.IsNull() && !v.IsUnknown() {
			return igmpSnoopingWireText(v) == want
		}
		factory, ok := igmpSnoopingFactory[field]
		return ok && factory == want
	}
	if is("enabled", "true") && is("querier_mode", "PRIMARY_AND_FAILOVER") && is("primary_querier", "") {
		diags.AddAttributeError(
			path.Root("igmp_snooping").AtName("primary_querier"),
			"IGMP Snooping Write Refused on This Controller",
			fmt.Sprintf("UniFi Network %s refuses an igmp_snooping write with enabled=true, "+
				"querier_mode=PRIMARY_AND_FAILOVER and no primary_querier. "+
				"An attribute left unset counts as the value the controller holds, or its "+
				"factory default on a fresh site. Set igmp_snooping.primary_querier, or set "+
				"igmp_snooping.querier_mode = \"OFF\".", version))
	}
	return diags
}

// igmpSnoopingWireText renders a known attribute value as the wire spells it.
func igmpSnoopingWireText(v attr.Value) string {
	switch v := v.(type) {
	case types.String:
		return v.ValueString()
	case types.Bool:
		return strconv.FormatBool(v.ValueBool())
	default:
		return ""
	}
}
