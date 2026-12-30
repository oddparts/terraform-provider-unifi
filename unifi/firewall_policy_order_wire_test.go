package unifi

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// orderedPolicies is a controller with policies from zone1 to zone2, named
// p1, p2 and so on, and the predefined policy that catches the rest.
func orderedPolicies(before, after []string) *wireCollection {
	col := firewallPolicyCollection()
	add := func(id string, index int, zone string, predefined bool) {
		col.docs = append(col.docs, map[string]any{
			"_id": id, "name": id, "action": "BLOCK", "index": index, "predefined": predefined,
			"source": map[string]any{"zone_id": "zone1"}, "destination": map[string]any{"zone_id": zone},
		})
	}
	add("predefined", math.MaxInt32, "zone2", true)
	add("elsewhere", 10000, "zone3", false)
	for i, id := range before {
		add(id, 10000+i, "zone2", false)
	}
	for i, id := range after {
		add(id, 40000+i, "zone2", false)
	}
	acceptReorders(col)
	return col
}

// acceptReorders numbers the policies as a reorder lists them. One it does not
// list keeps its index.
func acceptReorders(col *wireCollection) {
	col.reorder = func(body map[string]any) {
		for member, first := range map[string]int{"before_predefined_ids": 10000, "after_predefined_ids": 40000} {
			ids, _ := body[member].([]any)
			for i, id := range ids {
				at := slices.IndexFunc(col.docs, func(doc map[string]any) bool { return doc["_id"] == id })
				col.docs[at]["index"] = first + i
			}
		}
	}
}

func policyOrder(before, after []any) map[string]any {
	out := map[string]any{"source_zone_id": "zone1", "destination_zone_id": "zone2"}
	if before != nil {
		out["before_predefined_ids"] = before
	}
	if after != nil {
		out["after_predefined_ids"] = after
	}
	return out
}

func requireReorder(t *testing.T, c *wireController, before, after string) {
	t.Helper()
	writes := c.takeWrites()
	if len(writes) != 1 {
		t.Fatalf("sent %d writes, want one reorder: %v", len(writes), writes)
	}
	want := fmt.Sprintf("[%s] [%s]", before, after)
	if got := fmt.Sprint(writes[0].Body["before_predefined_ids"], " ", writes[0].Body["after_predefined_ids"]); got != want {
		t.Errorf("sent the order %s, want %s", got, want)
	}
}

func requireNoWrites(t *testing.T, c *wireController) {
	t.Helper()
	if writes := c.takeWrites(); len(writes) > 0 {
		t.Errorf("sent %v, want nothing", writes)
	}
}

func TestFirewallPolicyOrderWire(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p1", "p2", "p3"}, nil))
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	requireWire(t, "firewall_policy_order", c, r, []wireStep{
		{"create", policyOrder([]any{"p3", "p1", "p2"}, nil)},
		{"swap", policyOrder([]any{"p1", "p3", "p2"}, nil)},
		{"one goes after the predefined policies", policyOrder([]any{"p1", "p2"}, []any{"p3"})},
		{"one side removed keeps its policies there", policyOrder([]any{"p2", "p1"}, nil)},
		{"all go after", policyOrder([]any{}, []any{"p1", "p2", "p3"})},
	})
	r.destroy(t)
	requireNoWrites(t, c)
}

// The controller lists predefined policies only for a site with a gateway.
func TestFirewallPolicyOrderWithoutPredefinedPolicies(t *testing.T) {
	col := orderedPolicies([]string{"p1", "p2", "p3", "ui1"}, nil)
	col.docs = slices.DeleteFunc(col.docs, func(doc map[string]any) bool { return doc["_id"] == "predefined" })
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	r.apply(t, policyOrder([]any{"p2", "p3"}, []any{"p1"}))
	requireReorder(t, c, "p2 p3 ui1", "p1")
	r.apply(t, policyOrder(nil, []any{"p1", "p3"}))
	requireReorder(t, c, "p2 ui1", "p1 p3")
	r.requireNoChanges(t, policyOrder(nil, []any{"p1", "p3"}))
}

func TestFirewallPolicyOrderKeepsUnlistedPoliciesInPlace(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p1", "ui1", "p2", "p3", "ui2"}, []string{"ui3"}))
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	config := policyOrder([]any{"p3", "p1", "p2"}, nil)
	r.apply(t, config)
	requireReorder(t, c, "p3 ui1 p1 p2 ui2", "ui3")
	r.requireNoChanges(t, config)
	r.apply(t, policyOrder([]any{"p3", "p1"}, []any{"p2"}))
	requireReorder(t, c, "p3 ui1 p1 ui2", "ui3 p2")
}

func TestFirewallPolicyOrderThatHoldsSendsNothing(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p1", "ui1", "p2"}, nil))
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	r.apply(t, policyOrder([]any{"p1", "p2"}, nil))
	requireNoWrites(t, c)
}

func TestFirewallPolicyOrderSeesChangesMadeOutside(t *testing.T) {
	col := orderedPolicies([]string{"p1", "p2", "ui1"}, nil)
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	config := policyOrder([]any{"p1", "p2"}, nil)
	r.apply(t, config)

	col.reorder(policyOrder([]any{"ui1", "p1", "p2"}, nil))
	r.requireNoChanges(t, config)

	col.reorder(policyOrder([]any{"p2", "ui1", "p1"}, nil))
	if len(r.changes(t, config)) == 0 {
		t.Error("policies swapped in the UI plan nothing")
	}
	r.apply(t, config)
	requireReorder(t, c, "p1 ui1 p2", "")

	col.reorder(policyOrder([]any{"ui1", "p1"}, []any{"p2"}))
	if len(r.changes(t, config)) == 0 {
		t.Error("a policy moved after the predefined ones plans nothing")
	}
}

func TestFirewallPolicyOrderOfADeletedPolicy(t *testing.T) {
	col := orderedPolicies([]string{"p1", "p2", "p3"}, nil)
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	r.apply(t, policyOrder([]any{"p1", "p2", "p3"}, nil))
	col.docs = slices.DeleteFunc(col.docs, func(doc map[string]any) bool { return doc["_id"] == "p2" })
	r.refresh(t)
	r.requireAttr(t, "before_predefined_ids", []any{"p1", "p3"})
	r.requireNoChanges(t, policyOrder([]any{"p1", "p3"}, nil))

	diags, _ := r.tryApply(t, r.config(t, policyOrder([]any{"p1", "p2", "p3"}, nil)))
	requireDiagnostic(t, diags, "policy p2 is not a user-defined policy from zone zone1 to zone zone2")
	requireNoWrites(t, c)
}

func TestFirewallPolicyOrderRefusesPoliciesItCannotPlace(t *testing.T) {
	for id, want := range map[string]string{
		"elsewhere":  "policy elsewhere is not a user-defined policy",
		"predefined": "policy predefined is not a user-defined policy",
	} {
		c := newWireController(t, orderedPolicies([]string{"p1"}, nil))
		r := newWireResource(t, c.url, "unifi_firewall_policy_order")
		diags, _ := r.tryApply(t, r.config(t, policyOrder([]any{"p1", id}, nil)))
		requireDiagnostic(t, diags, want)
		requireNoWrites(t, c)
	}
}

func TestFirewallPolicyOrderValidatesTheLists(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p1"}, nil))
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	for want, config := range map[string]map[string]any{
		"Set before_predefined_ids":  policyOrder(nil, nil),
		"Policy p1 is listed twice.": policyOrder([]any{"p1"}, []any{"p1"}),
	} {
		resp, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: r.typeName, Config: dynamicValue(t, r.typ, r.config(t, config)),
		})
		if err != nil {
			t.Fatal(err)
		}
		requireDiagnostic(t, resp.Diagnostics, want)
	}
}

func TestFirewallPolicyOrderImport(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p2", "p1"}, []string{"p3"}))
	for _, id := range []string{"zone1:zone2", "default:zone1:zone2"} {
		r := newWireResource(t, c.url, "unifi_firewall_policy_order")
		r.importID(t, id)
		r.requireAttr(t, "id", "zone1:zone2")
		r.requireNoChanges(t, policyOrder([]any{"p2", "p1"}, []any{"p3"}))
	}
	r := newWireResource(t, c.url, "unifi_firewall_policy_order")
	r.importID(t, "zone2:zone1")
	if !r.state.IsNull() {
		t.Errorf("a pair without policies imported as %s", r.state)
	}
}

func TestFirewallPolicyOrderList(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p2", "p1"}, []string{"p3"}))
	client, err := ui.New(context.Background(), &ui.Config{BaseURL: c.url, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	r := newFirewallPolicyOrderKitResource()
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: &Client{ApiClient: client, Site: "default"}},
		&resource.ConfigureResponse{})
	orders, err := r.Spec.Backend.List(context.Background(), "default")
	if err != nil || len(orders) != 2 {
		t.Fatalf("listed %v, %v; want the pairs to zone3 and zone2", orders, err)
	}
	var model firewallPolicyOrderKitModel
	if diags := r.Spec.ToModel(context.Background(), &orders[1], &model, "default"); diags.HasError() {
		t.Fatal(diags)
	}
	got := fmt.Sprint(model.ID.ValueString(), " ", listedPolicies(model.BeforePredefinedIDs), listedPolicies(model.AfterPredefinedIDs))
	if want := "zone1:zone2 [p2 p1] [p3]"; got != want {
		t.Errorf("listed %s, want %s", got, want)
	}
}

// Two resources on one pair hold as long as their lists agree.
func TestTwoFirewallPolicyOrdersOfOnePair(t *testing.T) {
	c := newWireController(t, orderedPolicies([]string{"p1", "p2", "q1", "q2"}, nil))
	first := newWireResource(t, c.url, "unifi_firewall_policy_order")
	second := newWireResource(t, c.url, "unifi_firewall_policy_order")
	first.apply(t, policyOrder([]any{"p2", "p1"}, nil))
	second.apply(t, policyOrder([]any{"q2", "q1"}, nil))
	first.requireNoChanges(t, policyOrder([]any{"p2", "p1"}, nil))

	second.apply(t, policyOrder([]any{"p1", "p2"}, nil))
	if len(first.changes(t, policyOrder([]any{"p2", "p1"}, nil))) == 0 {
		t.Error("the first order does not see that the second undid it")
	}
}

// A reorder changes the index behind a policy's back.
func TestFirewallPolicyFollowsAReorder(t *testing.T) {
	col := firewallPolicyCollection()
	col.store = func(body map[string]any) {
		if body["index"] == nil {
			body["index"] = 10000 + len(col.docs)
		}
	}
	acceptReorders(col)
	c := newWireController(t, col)
	policy := func(name string) map[string]any { return merged(firewallPolicyBase(), map[string]any{"name": name}) }
	first, second := newWireResource(t, c.url, "unifi_firewall_policy"), newWireResource(t, c.url, "unifi_firewall_policy")
	first.apply(t, policy("first"))
	second.apply(t, policy("second"))
	stale := first.state

	order := newWireResource(t, c.url, "unifi_firewall_policy_order")
	order.apply(t, policyOrder([]any{objectID(t, second), objectID(t, first)}, nil))
	first.requireNoChanges(t, policy("first"))
	first.requireAttr(t, "index", 10001)

	// An update planned on the old index neither fails nor moves the policy back.
	first.state = stale
	first.apply(t, merged(policy("first"), map[string]any{"description": "changed"}))
	first.requireNoChanges(t, merged(policy("first"), map[string]any{"description": "changed"}))
	first.requireAttr(t, "index", 10001)
}

func TestFirewallPolicyOrderFollowsANetwork11Upgrade(t *testing.T) {
	policies := firewallPolicyCollection()
	policies.store = func(body map[string]any) {
		if body["index"] == nil {
			body["index"] = 10000 + len(policies.docs)
		}
	}
	acceptReorders(policies)
	// The destination is a built-in zone, which no resource follows.
	const external = "eeeeeeeeeeeeeeeeeeeeeeee"
	zones := &wireCollection{path: "/v2/api/site/default/firewall/zone", docs: []map[string]any{{"_id": external, "name": "External"}}}
	c := newWireController(t, zones, policies)
	zone := map[string]any{"name": "lan", "network_ids": []any{}}
	lan := newWireResource(t, c.url, "unifi_firewall_zone")
	lan.apply(t, zone)
	policy := func(name, source, destination string) map[string]any {
		return merged(firewallPolicyBase(), map[string]any{
			"name": name, "source": firewallPolicyEndpoint(source, nil), "destination": firewallPolicyEndpoint(destination, nil),
		})
	}
	oldLan := objectID(t, lan)
	first, second := lan.sibling(t, "unifi_firewall_policy"), lan.sibling(t, "unifi_firewall_policy")
	first.apply(t, policy("first", oldLan, external))
	second.apply(t, policy("second", oldLan, external))
	order := lan.sibling(t, "unifi_firewall_policy_order")
	config := func(source, destination string) map[string]any {
		return map[string]any{
			"source_zone_id": source, "destination_zone_id": destination,
			"before_predefined_ids": []any{objectID(t, second), objectID(t, first)},
		}
	}
	order.apply(t, config(oldLan, external)) // which leaves both indexes in state out of date

	c.version = "11.1.61"
	const newLan, newExternal = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	zones.docs[0]["_id"], zones.docs[1]["_id"] = newExternal, newLan
	for i, doc := range policies.docs {
		doc["_id"] = fmt.Sprintf("33333333-3333-4333-8333-33333333333%d", i)
		doc["source"].(map[string]any)["zone_id"] = newLan           //nolint:forcetypeassert // the documents this test stored
		doc["destination"].(map[string]any)["zone_id"] = newExternal //nolint:forcetypeassert // the documents this test stored
	}
	upgraded := newWireResource(t, c.url, "unifi_firewall_zone")
	c.takeWrites()
	for _, r := range []*wireResource{lan, first, second, order} {
		r.server = upgraded.server
		r.refresh(t)
	}
	order.requireAttr(t, "id", newLan+":"+newExternal)
	order.requireNoChanges(t, config(newLan, newExternal))
	requireNoWrites(t, c)
}

// A policy made in the UI has no resource that finds its new id.
func TestFirewallPolicyOrderKeepsWhatNetwork11LeavesUnresolved(t *testing.T) {
	const source, destination = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	for _, version := range []string{"11.1.61", "unknown"} {
		col := firewallPolicyCollection()
		for i := range 2 {
			col.docs = append(col.docs, map[string]any{
				"_id": fmt.Sprintf("%024x", i+1), "name": "ui", "action": "BLOCK", "index": 10000 + i,
				"source": map[string]any{"zone_id": source}, "destination": map[string]any{"zone_id": destination},
			})
		}
		c := newWireController(t, col)
		r := newWireResource(t, c.url, "unifi_firewall_policy_order")
		r.importID(t, source+":"+destination)

		c.version = version
		for i, doc := range col.docs {
			doc["_id"] = fmt.Sprintf("33333333-3333-4333-8333-33333333333%d", i)
			doc["source"] = map[string]any{"zone_id": "11111111-1111-4111-8111-111111111111"}
			doc["destination"] = map[string]any{"zone_id": "22222222-2222-4222-8222-222222222222"}
		}
		r.server = newWireResource(t, c.url, "unifi_firewall_policy_order").server
		resp, err := r.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
			TypeName: r.typeName, CurrentState: dynamicValue(t, r.typ, r.state), CurrentIdentity: r.identity, Private: r.private,
		})
		if err != nil {
			t.Fatal(err)
		}
		requireDiagnostic(t, resp.Diagnostics, "Stale Pre-Network-11 ID")
		if state, err := resp.NewState.Unmarshal(r.typ); err != nil || !state.Equal(r.state) {
			t.Errorf("version %s: state became %v, %v; want it kept", version, state, err)
		}
	}
}

func TestFirewallPolicyOrderRehomeNeedsOneZonePair(t *testing.T) {
	const source, destination, first, second = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb",
		"000000000000000000000001", "000000000000000000000002"
	for name, test := range map[string]struct {
		zones map[string]string
		other movedPolicy
		want  string
	}{
		"one pair":                     {nil, movedPolicy{"u-2", "u-a", "u-b"}, "u-a:u-b"},
		"policies apart":               {nil, movedPolicy{"u-2", "u-a", "u-c"}, ""},
		"zones and policies apart":     {map[string]string{source: "u-z"}, movedPolicy{"u-2", "u-a", "u-b"}, ""},
		"zones and policies in accord": {map[string]string{source: "u-a", destination: "u-b"}, movedPolicy{"u-2", "u-a", "u-b"}, "u-a:u-b"},
	} {
		t.Run(name, func(t *testing.T) {
			var zones, policies sync.Map
			for old, current := range test.zones {
				zones.Store(old, current)
			}
			policies.Store(first, movedPolicy{"u-1", "u-a", "u-b"})
			policies.Store(second, test.other)
			model := firewallPolicyOrderKitModel{
				ID: types.StringValue(source + ":" + destination), SourceZoneID: types.StringValue(source),
				DestinationZoneID: types.StringValue(destination), AfterPredefinedIDs: types.ListNull(types.StringType),
				BeforePredefinedIDs: types.ListValueMust(types.StringType, []attr.Value{types.StringValue(first), types.StringValue(second)}),
			}
			prior := model
			moved, err := firewallPolicyOrderRehome(&model, &zones, &policies)
			switch {
			case test.want == "" && (err == nil || !reflect.DeepEqual(model, prior)):
				t.Errorf("got %v, error %v; want the state kept and an error", model, err)
			case test.want != "" && (err != nil || !moved || model.ID.ValueString() != test.want):
				t.Errorf("moved to %s, error %v; want %s", model.ID, err, test.want)
			}
		})
	}
}

// sibling is another resource of the same configured provider.
func (r *wireResource) sibling(t *testing.T, typeName string) *wireResource {
	t.Helper()
	schemas, err := r.server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	schema := schemas.ResourceSchemas[typeName]
	typ, ok := schema.ValueType().(tftypes.Object)
	if !ok {
		t.Fatalf("the %s schema is not an object", typeName)
	}
	return &wireResource{server: r.server, typeName: typeName, schema: schema, typ: typ, state: tftypes.NewValue(typ, nil)}
}

func objectID(t *testing.T, r *wireResource) string {
	t.Helper()
	var id string
	if err := r.attr(t, "id").As(&id); err != nil {
		t.Fatalf("decode the id: %v", err)
	}
	return id
}

func requireDiagnostic(t *testing.T, diags []*tfprotov6.Diagnostic, want string) {
	t.Helper()
	var got []string
	for _, d := range diags {
		got = append(got, d.Summary+": "+d.Detail)
	}
	if !strings.Contains(strings.Join(got, "\n"), want) {
		t.Errorf("diagnostics are %q, want one with %q", got, want)
	}
}
