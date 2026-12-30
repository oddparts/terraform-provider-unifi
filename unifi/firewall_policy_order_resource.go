package unifi

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

type firewallPolicyOrderKitResource struct {
	resourcekit.Resource[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder]
	movedZones, movedPolicies *sync.Map
}

var (
	_ resource.Resource                     = &firewallPolicyOrderKitResource{}
	_ resource.ResourceWithImportState      = &firewallPolicyOrderKitResource{}
	_ resource.ResourceWithIdentity         = &firewallPolicyOrderKitResource{}
	_ resource.ResourceWithConfigValidators = &firewallPolicyOrderKitResource{}
	_ list.ListResource                     = &firewallPolicyOrderKitResource{}
	_ list.ListResourceWithConfigure        = &firewallPolicyOrderKitResource{}
)

func newFirewallPolicyOrderKitResource() *firewallPolicyOrderKitResource {
	r := &firewallPolicyOrderKitResource{}
	r.Spec = firewallPolicyOrderKitSpec()
	r.SchemaSpec = firewallPolicyOrderKitSchema()
	r.ListSurface = firewallPolicyOrderKitList()
	return r
}

func NewFirewallPolicyOrderResource() resource.Resource { return newFirewallPolicyOrderKitResource() }

func NewFirewallPolicyOrderListResource() list.ListResource {
	return newFirewallPolicyOrderKitResource()
}

func (r *firewallPolicyOrderKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = firewallPolicyOrderKitBackend(client.ApiClient)
	r.Spec.Patch = firewallPolicyOrderPatchBackend(client.ApiClient, &client.policyOrderLocks)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
	r.movedZones, r.movedPolicies = &client.movedZones, &client.movedPolicies
}

func (r *firewallPolicyOrderKitResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{firewallPolicyOrderValidator{}}
}

// Read follows the zone pair and its policies to their Network 11 ids first.
// An import of a pair without policies finds nothing to manage.
func (r *firewallPolicyOrderKitResource) Read(
	ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse,
) {
	var prior firewallPolicyOrderKitModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current := prior
	moved := false
	if r.movedZones != nil {
		var err error
		if moved, err = firewallPolicyOrderRehome(&current, r.movedZones, r.movedPolicies); err != nil {
			resp.Diagnostics.AddError(resourcekit.StaleIDSummary, resourcekit.DiagErrorText(err))
			return
		}
	}
	if moved {
		resp.Diagnostics.Append(req.State.Set(ctx, &current)...)
	}
	resp.Diagnostics.Append(r.unresolved(ctx, &current)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.Resource.Read(ctx, req, resp)
	if resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		return
	}
	if moved && resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), current.ID)...)
	}
	if prior.BeforePredefinedIDs.IsNull() && prior.AfterPredefinedIDs.IsNull() {
		var found firewallPolicyOrderKitModel
		resp.Diagnostics.Append(resp.State.Get(ctx, &found)...)
		if found.BeforePredefinedIDs.IsNull() && found.AfterPredefinedIDs.IsNull() {
			resp.State.RemoveResource(ctx)
		}
	}
}

// unresolved reports the zones and policies that keep an old id on Network 11.
// The controller lists none of them, so a read would find the order empty.
func (r *firewallPolicyOrderKitResource) unresolved(
	ctx context.Context, m *firewallPolicyOrderKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	old := slices.DeleteFunc(slices.Concat(
		[]string{m.SourceZoneID.ValueString(), m.DestinationZoneID.ValueString()},
		listedPolicies(m.BeforePredefinedIDs), listedPolicies(m.AfterPredefinedIDs),
	), func(id string) bool { return !legacyID.MatchString(id) })
	if len(old) == 0 {
		return diags
	}
	site := r.Site(m)
	major := 0
	if r.ControllerVersion != nil {
		major = resourcekit.ControllerMajor(r.ControllerVersion())
	}
	if major == 0 {
		orders, err := r.Spec.Backend.List(ctx, site)
		if err != nil {
			diags.AddError("Error Reading "+r.Spec.Subject, resourcekit.DiagErrorText(err))
			return diags
		}
		// The controller did not say its version, but one old id does.
		if len(orders) > 0 && !legacyID.MatchString(orders[0].SourceZoneID) {
			major = 11
		}
	}
	if major < 11 {
		return diags
	}
	diags.AddError(resourcekit.StaleIDSummary, fmt.Sprintf(
		"The controller is on Network 11 or later, which gave every firewall zone and policy a new id, and "+
			"the provider cannot tell what became of %s in this order. State is kept as it was.\n\n"+
			"To recover, run terraform state rm <address>, then import the order again with the new ids of its "+
			"zones (terraform import <address> %s:<source-zone-id>:<destination-zone-id>).",
		strings.Join(old, ", "), site))
	return diags
}

// ImportState takes "source:destination" or "site:source:destination".
func (r *firewallPolicyOrderKitResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	handle := req.ID
	if handle == "" && req.Identity != nil {
		var id types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &id)...)
		handle = id.ValueString()
	}
	parts := strings.Split(handle, ":")
	var site types.String
	if len(parts) == 3 {
		site, parts = types.StringValue(parts[0]), parts[1:]
	} else if resourcekit.HasStoredIdentity(req.Identity) {
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("site"), &site)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("site"), site)...)
	if len(parts) != 2 || slices.Contains(parts, "") {
		resp.Diagnostics.AddError("Invalid Import ID",
			"Import ID must be in format 'source_zone_id:destination_zone_id' or "+
				"'site:source_zone_id:destination_zone_id'")
		return
	}
	id := firewallPolicyOrderID(parts[0], parts[1])
	for name, value := range map[string]string{"id": id, "source_zone_id": parts[0], "destination_zone_id": parts[1]} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
	if resp.Identity != nil {
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("id"), id)...)
		resp.Diagnostics.Append(resp.Identity.SetAttribute(ctx, path.Root("site"), site)...)
	}
}

type firewallPolicyOrderValidator struct{}

func (firewallPolicyOrderValidator) Description(context.Context) string {
	return "at least one of before_predefined_ids and after_predefined_ids is set, and no policy is listed twice"
}

func (v firewallPolicyOrderValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (firewallPolicyOrderValidator) ValidateResource(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var before, after types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("before_predefined_ids"), &before)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("after_predefined_ids"), &after)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if before.IsNull() && after.IsNull() {
		resp.Diagnostics.AddError("No Policies To Order",
			"Set before_predefined_ids, after_predefined_ids or both.")
	}
	seen := map[string]bool{}
	for _, value := range slices.Concat(before.Elements(), after.Elements()) {
		id, ok := value.(types.String)
		if !ok || id.IsNull() || id.IsUnknown() {
			continue
		}
		if seen[id.ValueString()] {
			resp.Diagnostics.AddError("Policy Listed Twice",
				fmt.Sprintf("Policy %s is listed twice. A policy has one position.", id.ValueString()))
		}
		seen[id.ValueString()] = true
	}
}

// firewallPolicyOrderRehome moves prior to the ids Network 11 gave its zones
// and policies, and reports whether any changed. A built-in zone is only known
// through a listed policy, which the refresh of that policy has recorded. It
// changes nothing when they do not all lead to one zone pair.
func firewallPolicyOrderRehome(prior *firewallPolicyOrderKitModel, zones, policies *sync.Map) (bool, error) {
	source, destination := prior.SourceZoneID.ValueString(), prior.DestinationZoneID.ValueString()
	from, to := movedZone(zones, source), movedZone(zones, destination)
	changed := false
	var apart []string
	follow := func(zone *string, old, current string) {
		if *zone == old && legacyID.MatchString(old) {
			*zone = current
		}
		if *zone != current {
			apart = append(apart, current)
		}
	}
	move := func(ids types.List) types.List {
		if ids.IsNull() {
			return ids
		}
		var out []attr.Value
		for _, value := range ids.Elements() {
			id, _ := value.(types.String)
			if found, ok := policies.Load(id.ValueString()); ok {
				policy := found.(movedPolicy) //nolint:forcetypeassert // only firewallPolicyRehome stores here
				follow(&from, source, policy.source)
				follow(&to, destination, policy.destination)
				changed = true
				id = types.StringValue(policy.id)
			}
			out = append(out, id)
		}
		return types.ListValueMust(types.StringType, out)
	}
	before, after := move(prior.BeforePredefinedIDs), move(prior.AfterPredefinedIDs)
	if len(apart) > 0 {
		return false, fmt.Errorf("the policies in the order %s are between different zones on Network 11 (%s to %s, and %s), "+
			"so the provider cannot tell which zone pair it orders. State is kept as it was.\n\n"+
			"To recover, run terraform state rm <address>, then import the order again as "+
			"<site>:<source-zone-id>:<destination-zone-id>", prior.ID.ValueString(), from, to, strings.Join(apart, ", "))
	}
	if !changed && from == source && to == destination {
		return false, nil
	}
	prior.BeforePredefinedIDs, prior.AfterPredefinedIDs = before, after
	prior.SourceZoneID, prior.DestinationZoneID = types.StringValue(from), types.StringValue(to)
	prior.ID = types.StringValue(firewallPolicyOrderID(from, to))
	return true, nil
}

func movedZone(zones *sync.Map, id string) string {
	if current, ok := zones.Load(id); ok {
		return current.(string) //nolint:forcetypeassert // only firewallZoneRehome stores here
	}
	return id
}
