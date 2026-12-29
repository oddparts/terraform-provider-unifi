package unifi

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
)

// externalSourceTarget is the source matching target that breaks the
// controller's firewall-policy list: on UniFi Network 10.6.109 and 11.1.61 a
// create carrying it answers HTTP 500 with no id, and every later list answers
// HTTP 500 until the policy is removed outside Terraform. go-unifi reads a
// policy through that list, so one such policy fails every unifi_firewall_policy
// in the site.
const externalSourceTarget = "EXTERNAL_SOURCE"

// externalSourceRefusal reports why EXTERNAL_SOURCE is refused on the
// controller running version, or "" when go-unifi has measured that release
// accepting it. A release go-unifi has not measured is refused too, since a
// missing measurement is not evidence the bug is fixed.
func externalSourceRefusal(version string) string {
	behavior := ui.BehaviorFor(version)
	measured := version != "" && behavior.Release == version
	vocabulary := behavior.FieldEnums["FirewallPolicy"]["source.matching_target"]
	if measured {
		if _, ok := vocabulary.Accepted[externalSourceTarget]; ok {
			return ""
		}
	}
	const breaks = "On UniFi Network 10.6.109 and 11.1.61, creating a policy with " +
		"source.matching_target = EXTERNAL_SOURCE leaves the controller's " +
		"firewall-policy list answering HTTP 500 until the policy is removed outside " +
		"Terraform. Whether removing it restores the list has not been measured. Every " +
		"unifi_firewall_policy in the site reads through that list, so all of them would fail."
	switch {
	case !measured:
		return fmt.Sprintf("%s This controller's release (%q) has not been measured, so the "+
			"provider refuses the value rather than risk the site's policies.", breaks, version)
	case slices.Contains(vocabulary.Refused, externalSourceTarget):
		return fmt.Sprintf("%s go-unifi measured %s refusing it.", breaks, version)
	default:
		return fmt.Sprintf("%s go-unifi has not measured %s accepting it.", breaks, version)
	}
}

// ModifyPlan runs the kit's own plan checks, plans away a match the
// configuration moved off, then refuses EXTERNAL_SOURCE as a source target on
// any release go-unifi has not measured accepting it.
func (r *firewallPolicyKitResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	r.Resource.ModifyPlan(ctx, req, resp)
	if req.Plan.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	version := ""
	if r.ControllerVersion != nil {
		version = r.ControllerVersion()
	}
	firewallPolicyPlanMatches(ctx, ui.BehaviorFor(version), req, resp)
	var target types.String
	at := path.Root("source").AtName("matching_target")
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, at, &target)...)
	if resp.Diagnostics.HasError() || target.ValueString() != externalSourceTarget {
		return
	}
	if detail := externalSourceRefusal(version); detail != "" {
		resp.Diagnostics.AddAttributeError(at, "EXTERNAL_SOURCE would break the controller's policy list", detail)
	}
}

var _ resource.ResourceWithModifyPlan = &firewallPolicyKitResource{}
