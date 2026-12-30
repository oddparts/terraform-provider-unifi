package unifi

import (
	"context"
	"encoding/json"
	"regexp"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// Network 11 maps no old firewall zone id, so a policy records the names of its
// zones in private state to be found again by.

// legacyID is an id from before Network 11.
var legacyID = regexp.MustCompile(`^[0-9a-f]{24}$`)

const policyZonesKey = "zone_names"

// policyZoneNames carries the recorded names, by old zone id, to
// firewallPolicyRehome.
type policyZoneNames struct{}

// zoneNames reads the zones of a site once, and again for an id it lacks.
type zoneNames struct {
	mu    sync.Mutex
	sites map[string]map[string]string
}

func (z *zoneNames) of(ctx context.Context, client *ui.ApiClient, site, id string) (string, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if name := z.sites[site][id]; name != "" {
		return name, nil
	}
	zones, err := client.ListFirewallZone(ctx, site)
	if err != nil {
		return "", err
	}
	names := make(map[string]string, len(zones))
	for i := range zones {
		names[zones[i].ID] = util.OrZero(zones[i].Name)
	}
	if z.sites == nil {
		z.sites = map[string]map[string]string{}
	}
	z.sites[site] = names
	return names[id], nil
}

func (r *firewallPolicyKitResource) Create(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
) {
	r.Resource.Create(ctx, req, resp)
	if !resp.Diagnostics.HasError() && resp.Private != nil {
		resp.Diagnostics.Append(r.recordZones(ctx, resp.State, resp.Private.SetKey)...)
	}
}

func (r *firewallPolicyKitResource) Update(
	ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse,
) {
	r.Resource.Update(ctx, req, resp)
	if !resp.Diagnostics.HasError() && resp.Private != nil {
		resp.Diagnostics.Append(r.recordZones(ctx, resp.State, resp.Private.SetKey)...)
	}
}

func (r *firewallPolicyKitResource) Read(
	ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse,
) {
	recorded, diags := req.Private.GetKey(ctx, policyZonesKey)
	resp.Diagnostics.Append(diags...)
	names := map[string]string{}
	if len(recorded) > 0 && json.Unmarshal(recorded, &names) == nil {
		ctx = context.WithValue(ctx, policyZoneNames{}, names)
	}
	r.Resource.Read(ctx, req, resp)
	if !resp.Diagnostics.HasError() && resp.Private != nil {
		resp.Diagnostics.Append(r.recordZones(ctx, resp.State, resp.Private.SetKey)...)
	}
}

// recordZones is best effort: without a name the policy only has to be
// imported again after the upgrade.
func (r *firewallPolicyKitResource) recordZones(
	ctx context.Context, state tfsdk.State, set func(context.Context, string, []byte) diag.Diagnostics,
) diag.Diagnostics {
	if state.Raw.IsNull() || r.zones == nil {
		return nil
	}
	var model firewallPolicyKitModel
	if diags := state.Get(ctx, &model); diags.HasError() {
		return diags
	}
	names := map[string]string{}
	for _, id := range []string{objectZoneID(model.Source), objectZoneID(model.Destination)} {
		if !legacyID.MatchString(id) {
			continue
		}
		if name, err := r.zones.of(ctx, r.api, r.Site(&model), id); err == nil && name != "" {
			names[id] = name
		}
	}
	if len(names) == 0 {
		return nil
	}
	recorded, err := json.Marshal(names)
	if err != nil {
		return nil
	}
	return set(ctx, policyZonesKey, recorded)
}
