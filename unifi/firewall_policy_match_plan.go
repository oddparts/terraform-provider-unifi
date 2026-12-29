package unifi

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
)

// firewallPolicyMatchAlternatives are the two ways to state one target's match.
var firewallPolicyMatchAlternatives = [][2]string{
	{"ips", "ip_group_id"}, {"macs", "mac_group_id"}, {"web_domains", "web_group_id"},
}

// firewallPolicyPlanMatches removes from the plan what an endpoint matched
// before its configuration moved on. The match attributes are computed, so the
// plan would otherwise keep sending the old values.
func firewallPolicyPlanMatches(
	ctx context.Context, behavior ui.ReleaseBehavior, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse,
) {
	if req.State.Raw.IsNull() {
		return
	}
	for _, side := range []string{"source", "destination"} {
		var config, state, planned types.Object
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(side), &config)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(side), &state)...)
		resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(side), &planned)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if config.IsNull() || config.IsUnknown() || state.IsNull() || planned.IsNull() || planned.IsUnknown() {
			continue
		}
		next, diags := types.ObjectValue(planned.AttributeTypes(ctx),
			firewallPolicyPlanMatch(behavior, side, config.Attributes(), state.Attributes(), planned.Attributes()))
		resp.Diagnostics.Append(diags...)
		if !next.Equal(planned) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(side), next)...)
		}
	}
}

func firewallPolicyPlanMatch(
	behavior ui.ReleaseBehavior, side string, config, state, planned map[string]attr.Value,
) map[string]attr.Value {
	target, ok := planned["matching_target"].(types.String)
	if !ok {
		return planned
	}
	moved := !target.Equal(state["matching_target"])
	// The controller fills in web_matching_type for a WEB target.
	if set, ok := config["web_matching_type"]; ok && set.IsNull() && moved && (target.IsUnknown() || target.ValueString() == "WEB") {
		planned["web_matching_type"] = types.StringUnknown()
	}
	if target.IsUnknown() {
		planned["matching_target_type"] = types.StringUnknown()
		return planned
	}
	// drop leaves an attribute the configuration sets for the controller to judge.
	drop := func(name string) {
		if set, ok := config[name]; ok && set.IsNull() {
			planned[name] = firewallPolicyNoMatch(planned[name])
		}
	}
	branch := side + ".matching_target=" + target.ValueString()
	if moved && slices.Contains(behavior.Branches["FirewallPolicy"], branch) {
		for name := range planned {
			stored, governed := behavior.AppliesWhen["FirewallPolicy"][side+"."+name]
			if governed && !slices.Contains(stored, branch) {
				drop(name)
			}
		}
	}
	for _, pair := range firewallPolicyMatchAlternatives {
		for i, name := range pair {
			set, ok := config[name]
			if ok && firewallPolicyMatches(set) && !planned[name].Equal(state[name]) {
				drop(pair[1-i])
			}
		}
	}
	if had, has := firewallPolicyNamesGroup(state, state), firewallPolicyNamesGroup(planned, config); moved || had != has {
		kind, _ := planned["matching_target_type"].(types.String)
		byGroup := kind.ValueString() == "OBJECT" || kind.ValueString() == "LIST"
		// The controller keeps the type of a policy that goes back to ANY.
		untyped := target.ValueString() != "ANY" && (kind.ValueString() == "" || kind.ValueString() == "ANY")
		switch {
		case has && !byGroup:
			planned["matching_target_type"] = types.StringValue("OBJECT")
		case !has && (byGroup || untyped):
			planned["matching_target_type"] = types.StringValue("SPECIFIC")
		}
	}
	return planned
}

// firewallPolicyNamesGroup reports a match by firewall group. An unknown id
// counts only where config sets it: any other is just not decided yet.
func firewallPolicyNamesGroup(endpoint, config map[string]attr.Value) bool {
	return slices.ContainsFunc(firewallPolicyMatchAlternatives, func(pair [2]string) bool {
		id, ok := endpoint[pair[1]]
		if ok && id.IsUnknown() {
			return !config[pair[1]].IsNull()
		}
		return ok && firewallPolicyMatches(id)
	})
}

// firewallPolicyMatches reports a value that matches something, or may.
func firewallPolicyMatches(value attr.Value) bool {
	switch value := value.(type) {
	case types.String:
		return value.IsUnknown() || value.ValueString() != ""
	case types.List:
		return value.IsUnknown() || len(value.Elements()) > 0
	case types.Bool:
		return value.ValueBool()
	}
	return false
}

// firewallPolicyNoMatch is value once the policy no longer matches on it, in
// the form the controller's answer is read into state.
func firewallPolicyNoMatch(value attr.Value) attr.Value {
	if value.IsUnknown() || !firewallPolicyMatches(value) {
		return value
	}
	switch value.(type) {
	case types.String:
		return types.StringNull()
	case types.List:
		return types.ListNull(types.StringType)
	case types.Bool:
		return types.BoolValue(false)
	}
	return value
}
