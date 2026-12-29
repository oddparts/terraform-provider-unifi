package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// On Network 11 a network's purpose follows its firewall zone. A guest network
// sent without a zone is stored as corporate in the Internal zone; sent with
// the hotspot zone (the built-in guest zone, zone_key "hotspot") it is stored
// as guest. So when the configuration leaves firewall_zone_id to the
// provider, the zone has to follow the purpose, and it has to be in the plan:
// an update only writes the attributes the plan sets.

// guestZoneDecision says what the plan's firewall_zone_id must be, given the
// planned and prior purpose and zone and the site's hotspot zone. It returns
// the zone to plan ("" to leave it), or a non-empty problem to report.
func guestZoneDecision(plannedPurpose, priorPurpose, plannedZone, priorZone, hotspot string) (zone, problem string) {
	if plannedPurpose == ui.PurposeGuest {
		if hotspot == "" {
			return "", "A guest network on UniFi Network 11 belongs in the hotspot zone, and " +
				"this site has no zone with zone_key \"hotspot\". Set firewall_zone_id."
		}
		if plannedZone != hotspot {
			return hotspot, ""
		}
		return "", ""
	}
	// Leaving guest while the zone stays hotspot: 11.x would keep storing the
	// network as guest, and the plan would never converge.
	if priorPurpose == ui.PurposeGuest && priorZone != "" && priorZone == hotspot && plannedZone == priorZone {
		return "", "On UniFi Network 11 a network's purpose follows its firewall zone, " +
			"and this network is in the hotspot zone, so changing purpose away from guest " +
			"would not take effect. Set firewall_zone_id to the zone it should move to."
	}
	return "", ""
}

// planGuestZone applies guestZoneDecision to the plan, on 11.x only, and only
// when the configuration leaves firewall_zone_id to the provider.
func (r *networkKitResource) planGuestZone(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	if r.api == nil || r.ControllerVersion == nil ||
		resourcekit.ControllerMajor(r.ControllerVersion()) < 11 {
		return
	}
	var configZone types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("firewall_zone_id"), &configZone)...)
	if resp.Diagnostics.HasError() || !configZone.IsNull() {
		return
	}
	var plan netModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Purpose.IsUnknown() {
		return
	}
	var prior netModel
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	plannedPurpose, priorPurpose := plan.Purpose.ValueString(), prior.Purpose.ValueString()
	if plannedPurpose != ui.PurposeGuest && priorPurpose != ui.PurposeGuest {
		return // nothing here involves the hotspot zone; skip the lookup
	}
	zones, err := r.api.ListFirewallZone(ctx, r.Site(&plan))
	if err != nil {
		resp.Diagnostics.AddError("Error Finding the Hotspot Zone",
			"Listing the site's firewall zones failed: "+resourcekit.DiagErrorText(err))
		return
	}
	hotspot := ""
	for i := range zones {
		if util.OrZero(zones[i].ZoneKey) == "hotspot" {
			hotspot = zones[i].ID
			break
		}
	}
	zone, problem := guestZoneDecision(plannedPurpose, priorPurpose,
		plan.FirewallZoneID.ValueString(), prior.FirewallZoneID.ValueString(), hotspot)
	if problem != "" {
		resp.Diagnostics.AddAttributeError(path.Root("purpose"), "Firewall Zone Does Not Follow Purpose", problem)
		return
	}
	if zone != "" {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("firewall_zone_id"), zone)...)
	}
}
