package unifi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_policy_order"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// The controller has no order object: it is read off the policies' indexes and
// written through the batch-reorder command. ui.FirewallPolicyOrder is both the
// write, holding the listed ids, and the answer, holding every policy the user
// made between the two zones.

func firewallPolicyOrderKitSpec() resourcekit.Spec[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder] {
	return resourcekit.Spec[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder]{
		TypeName: "firewall_policy_order",
		Subject:  "Firewall Policy Order",
		New:      func() *ui.FirewallPolicyOrder { return &ui.FirewallPolicyOrder{} },
		ID:       func(m *firewallPolicyOrderKitModel) *types.String { return &m.ID },
		Site:     func(m *firewallPolicyOrderKitModel) *types.String { return &m.Site },
		Timeouts: func(m *firewallPolicyOrderKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(firewallPolicyOrderGenFields(),
			[]resourcekit.Field[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder]{
				resourcekit.CustomField[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder, ui.FirewallPolicyOrder]{
					Wires: []string{"source_zone_id", "destination_zone_id", "before_predefined_ids", "after_predefined_ids"},
					Write: firewallPolicyOrderWrite,
					Read:  firewallPolicyOrderRead,
				},
			}),
		Backend: firewallPolicyOrderKitBackend(nil),
		Patch:   firewallPolicyOrderPatchBackend(nil, nil),
	}
}

func firewallPolicyOrderWrite(
	_ context.Context, c resourcekit.Change[firewallPolicyOrderKitModel], p *ui.FirewallPolicyOrder,
) diag.Diagnostics {
	p.SourceZoneID, p.DestinationZoneID = c.Next.SourceZoneID.ValueString(), c.Next.DestinationZoneID.ValueString()
	p.BeforePredefinedIDs = listedPolicies(c.Next.BeforePredefinedIDs)
	p.AfterPredefinedIDs = listedPolicies(c.Next.AfterPredefinedIDs)
	return nil
}

// firewallPolicyOrderRead keeps the policies the resource already lists, in the
// order and on the side the controller has them. Without a list, as on an
// import, it takes them all.
func firewallPolicyOrderRead(
	ctx context.Context, sdk *ui.FirewallPolicyOrder,
	in resourcekit.Received[firewallPolicyOrderKitModel], model *firewallPolicyOrderKitModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	listed := slices.Concat(listedPolicies(in.Known.BeforePredefinedIDs), listedPolicies(in.Known.AfterPredefinedIDs))
	all := in.Known.BeforePredefinedIDs.IsNull() && in.Known.AfterPredefinedIDs.IsNull()
	read := func(ids []string, known types.List) types.List {
		held := []string{}
		for _, id := range ids {
			if all || slices.Contains(listed, id) {
				held = append(held, id)
			}
		}
		if len(held) == 0 && known.IsNull() {
			return types.ListNull(types.StringType)
		}
		value, more := types.ListValueFrom(ctx, types.StringType, held)
		diags.Append(more...)
		return value
	}
	model.SourceZoneID = types.StringValue(sdk.SourceZoneID)
	model.DestinationZoneID = types.StringValue(sdk.DestinationZoneID)
	model.BeforePredefinedIDs = read(sdk.BeforePredefinedIDs, in.Known.BeforePredefinedIDs)
	model.AfterPredefinedIDs = read(sdk.AfterPredefinedIDs, in.Known.AfterPredefinedIDs)
	return diags
}

func listedPolicies(list types.List) []string {
	var ids []string
	for _, value := range list.Elements() {
		if id, ok := value.(types.String); ok {
			ids = append(ids, id.ValueString())
		}
	}
	return ids
}

func firewallPolicyOrderKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_firewall_policy_order.FirewallPolicyOrderResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

func firewallPolicyOrderKitList() resourcekit.ListSpec[ui.FirewallPolicyOrder] {
	return resourcekit.ListSpec[ui.FirewallPolicyOrder]{
		ConfigSchema: resourcekit.ListSchema("firewall policy orders", []string{"source_zone_id", "destination_zone_id"}),
		DisplayName: func(s *ui.FirewallPolicyOrder) string {
			return firewallPolicyOrderID(s.SourceZoneID, s.DestinationZoneID)
		},
		Filters: map[string]func(*ui.FirewallPolicyOrder) string{
			"source_zone_id":      func(s *ui.FirewallPolicyOrder) string { return s.SourceZoneID },
			"destination_zone_id": func(s *ui.FirewallPolicyOrder) string { return s.DestinationZoneID },
		},
	}
}

func firewallPolicyOrderKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.FirewallPolicyOrder] {
	return resourcekit.Backend[ui.FirewallPolicyOrder]{
		GetID: func(s *ui.FirewallPolicyOrder) string {
			return firewallPolicyOrderID(s.SourceZoneID, s.DestinationZoneID)
		},
		Read: func(ctx context.Context, site, id string) (*ui.FirewallPolicyOrder, error) {
			policies, err := client.ListFirewallPolicy(ctx, site)
			if err != nil {
				return nil, err
			}
			source, destination, _ := strings.Cut(id, ":")
			return firewallPolicyOrderOf(policies, source, destination), nil
		},
		// The policies outlive the resource, in the order they have.
		Delete: func(context.Context, string, string) error { return nil },
		List: func(ctx context.Context, site string) ([]ui.FirewallPolicyOrder, error) {
			policies, err := client.ListFirewallPolicy(ctx, site)
			if err != nil {
				return nil, err
			}
			var orders []ui.FirewallPolicyOrder
			seen := map[string]bool{}
			for i := range policies {
				source, destination := firewallPolicyZones(&policies[i])
				id := firewallPolicyOrderID(source, destination)
				if util.OrZero(policies[i].Predefined) || seen[id] {
					continue
				}
				seen[id] = true
				orders = append(orders, *firewallPolicyOrderOf(policies, source, destination))
			}
			return orders, nil
		},
	}
}

func firewallPolicyOrderPatchBackend(
	client *ui.ApiClient, locks *siteLocks,
) resourcekit.Patcher[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder] {
	apply := func(ctx context.Context, site string, wanted *ui.FirewallPolicyOrder) (*ui.FirewallPolicyOrder, error) {
		defer locks.lock(site)()
		return firewallPolicyReorder(ctx, client, site, wanted)
	}
	return resourcekit.PatchBackend[firewallPolicyOrderKitModel, ui.FirewallPolicyOrder, ui.FirewallPolicyOrder]{
		Create: func(
			ctx context.Context, site string, _ resourcekit.Change[firewallPolicyOrderKitModel], p *ui.FirewallPolicyOrder,
		) (*ui.FirewallPolicyOrder, error) {
			return apply(ctx, site, p)
		},
		Patch: func(ctx context.Context, site, _ string, p *ui.FirewallPolicyOrder) (*ui.FirewallPolicyOrder, error) {
			return apply(ctx, site, p)
		},
	}
}

// firewallPolicyReorder sends every policy of the zone pair, not only the
// listed ones, so none is left for the controller to place.
func firewallPolicyReorder(
	ctx context.Context, client *ui.ApiClient, site string, wanted *ui.FirewallPolicyOrder,
) (*ui.FirewallPolicyOrder, error) {
	policies, err := client.ListFirewallPolicy(ctx, site)
	if err != nil {
		return nil, err
	}
	now := firewallPolicyOrderOf(policies, wanted.SourceZoneID, wanted.DestinationZoneID)
	next, err := firewallPolicyPlace(now, wanted)
	if err != nil {
		return nil, err
	}
	if slices.Equal(next.BeforePredefinedIDs, now.BeforePredefinedIDs) &&
		slices.Equal(next.AfterPredefinedIDs, now.AfterPredefinedIDs) {
		return now, nil
	}
	if _, err := client.ReorderFirewallPolicies(ctx, site, next); err != nil {
		return nil, err
	}
	if policies, err = client.ListFirewallPolicy(ctx, site); err != nil {
		return nil, err
	}
	return firewallPolicyOrderOf(policies, wanted.SourceZoneID, wanted.DestinationZoneID), nil
}

// firewallPolicyPlace arranges the wanted policies among the positions they
// hold in now, so that every other policy keeps its own. One that comes from
// the other side goes last.
func firewallPolicyPlace(now, wanted *ui.FirewallPolicyOrder) (*ui.FirewallPolicyOrder, error) {
	held := slices.Concat(now.BeforePredefinedIDs, now.AfterPredefinedIDs)
	listed := map[string]bool{}
	var problems []error
	for _, id := range slices.Concat(wanted.BeforePredefinedIDs, wanted.AfterPredefinedIDs) {
		switch {
		case listed[id]:
			problems = append(problems, fmt.Errorf("policy %s is listed twice", id))
		case !slices.Contains(held, id):
			problems = append(problems, fmt.Errorf("policy %s is not a user-defined policy from zone %s to zone %s: "+
				"it was deleted, has other zones, or is predefined", id, wanted.SourceZoneID, wanted.DestinationZoneID))
		}
		listed[id] = true
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	place := func(current, next []string) []string {
		var out []string
		for _, id := range current {
			switch {
			case !listed[id]:
				out = append(out, id)
			case len(next) > 0:
				out, next = append(out, next[0]), next[1:]
			}
		}
		return append(out, next...)
	}
	return &ui.FirewallPolicyOrder{
		SourceZoneID: wanted.SourceZoneID, DestinationZoneID: wanted.DestinationZoneID,
		BeforePredefinedIDs: place(now.BeforePredefinedIDs, wanted.BeforePredefinedIDs),
		AfterPredefinedIDs:  place(now.AfterPredefinedIDs, wanted.AfterPredefinedIDs),
	}, nil
}

// firewallPolicyAfterPredefined is the first index the controller gives a
// policy after the predefined ones. Those are no guide themselves: the last has
// the highest index there is, and a site without a gateway lists none.
const firewallPolicyAfterPredefined = 40000

// firewallPolicyOrderOf reads the order of one zone pair off its policies.
func firewallPolicyOrderOf(policies []ui.FirewallPolicy, source, destination string) *ui.FirewallPolicyOrder {
	order := &ui.FirewallPolicyOrder{SourceZoneID: source, DestinationZoneID: destination}
	index := func(p ui.FirewallPolicy) int64 {
		if p.Index == nil {
			return math.MaxInt64
		}
		return *p.Index
	}
	var pair []ui.FirewallPolicy
	for i := range policies {
		if from, to := firewallPolicyZones(&policies[i]); from == source && to == destination {
			pair = append(pair, policies[i])
		}
	}
	slices.SortStableFunc(pair, func(a, b ui.FirewallPolicy) int { return cmp.Compare(index(a), index(b)) })
	for i := range pair {
		switch {
		case util.OrZero(pair[i].Predefined):
		case util.OrZero(pair[i].Index) >= firewallPolicyAfterPredefined:
			order.AfterPredefinedIDs = append(order.AfterPredefinedIDs, pair[i].ID)
		default:
			order.BeforePredefinedIDs = append(order.BeforePredefinedIDs, pair[i].ID)
		}
	}
	return order
}

func firewallPolicyZones(p *ui.FirewallPolicy) (source, destination string) {
	if p.Source != nil {
		source = util.OrZero(p.Source.ZoneID)
	}
	if p.Destination != nil {
		destination = util.OrZero(p.Destination.ZoneID)
	}
	return source, destination
}

func firewallPolicyOrderID(source, destination string) string { return source + ":" + destination }
