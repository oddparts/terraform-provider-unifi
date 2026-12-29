package unifi

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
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

// igmpSnoopingRequiredOnUpdate checks a planned igmp_snooping write against
// the branches the release records as refused without some field. A field
// the configuration leaves unset is judged by its value in prior state,
// which is what the controller holds, or else by the measured factory
// default. A value not yet known at plan time is not judged, and neither is a
// field with no value from any of the three.
func igmpSnoopingRequiredOnUpdate(version string, config, prior types.Object) diag.Diagnostics {
	var diags diag.Diagnostics
	if !settingSectionConfigured(config) {
		return diags
	}
	behavior := ui.BehaviorFor(version)
	defaults := behavior.FactoryDefaults["SettingIgmpSnooping"]
	configured := config.Attributes()
	var stored map[string]attr.Value
	if settingSectionConfigured(prior) {
		stored = prior.Attributes()
	}
	value := func(field string) (string, bool) {
		if v, ok := configured[field]; ok && !v.IsNull() {
			if v.IsUnknown() {
				return "", false
			}
			return igmpSnoopingWireText(v)
		}
		if v, ok := stored[field]; ok && !v.IsNull() && !v.IsUnknown() {
			return igmpSnoopingWireText(v)
		}
		d, ok := defaults[field]
		return d, ok
	}

	branches := behavior.RequiredOnUpdateWhen["SettingIgmpSnooping"]
	keys := make([]string, 0, len(branches))
	for key := range branches {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !igmpSnoopingBranchSelected(key, value) {
			continue
		}
		for _, field := range branches[key] {
			got, known := value(field)
			if !known || got != "" {
				continue
			}
			diags.AddAttributeError(
				path.Root("igmp_snooping").AtName(field),
				"IGMP Snooping Write Refused on This Controller",
				fmt.Sprintf("UniFi Network %s refuses an igmp_snooping write with %s and no %s. "+
					"An attribute left unset counts as the value the controller holds, or its "+
					"factory default on a fresh site. Set igmp_snooping.%s, or set "+
					"igmp_snooping.querier_mode = \"OFF\".",
					version, strings.ReplaceAll(key, ",", ", "), field, field))
		}
	}
	return diags
}

// igmpSnoopingBranchSelected reports whether every field=value pair in key
// holds. A pair whose field has no known value does not select the branch.
func igmpSnoopingBranchSelected(key string, value func(string) (string, bool)) bool {
	for _, pair := range strings.Split(key, ",") {
		field, want, ok := strings.Cut(pair, "=")
		if !ok {
			return false
		}
		got, known := value(field)
		if !known || got != want {
			return false
		}
	}
	return true
}

// igmpSnoopingWireText renders a known attribute value the way a branch key
// spells it.
func igmpSnoopingWireText(v attr.Value) (string, bool) {
	switch v := v.(type) {
	case types.String:
		return v.ValueString(), true
	case types.Bool:
		return strconv.FormatBool(v.ValueBool()), true
	default:
		return "", false
	}
}
