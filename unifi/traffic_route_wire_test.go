package unifi

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

const (
	trafficRouteWAN    = "0000000000000000000000b1"
	trafficRouteTunnel = "0000000000000000000000b2"
)

// trafficRouteCollections has the second WAN before the first: only the group
// tells which one is the site's default.
func trafficRouteCollections() []*wireCollection {
	return []*wireCollection{
		{path: "/v2/api/site/default/trafficroutes"},
		{path: "/api/s/default/rest/networkconf", v1: true, docs: []map[string]any{
			{"_id": "0000000000000000000000b0", "purpose": "wan", "wan_networkgroup": "WAN2", "wan_type": "dhcp"},
			{"_id": trafficRouteTunnel, "purpose": "vpn-client", "name": "tunnel"},
			{"_id": trafficRouteWAN, "purpose": "wan", "wan_networkgroup": "WAN", "wan_type": "dhcp"},
		}},
		{path: "/v2/api/site/branch/trafficroutes"},
	}
}

// trafficRouteReported is a controller that fills in what the resource only
// reads.
func trafficRouteReported() []*wireCollection {
	collections := trafficRouteCollections()
	collections[0].answer = func(doc map[string]any) {
		doc["hidden_id"], doc["origin_id"], doc["origin_type"], doc["predefined"] = "hidden-1", "origin-1", "TEMPLATE", true
		doc["cloud_template"] = map[string]any{
			"config_id": "config-1", "orchestration_id": "orchestration-1", "organization_id": "organization-1",
			"revision_id": "revision-1", "allow_overrides": true, "detached": false, "order": 3,
		}
	}
	return collections
}

func trafficRouteTo(destination map[string]any) map[string]any {
	return map[string]any{"description": "stream", "network_id": trafficRouteTunnel, "destination": destination}
}

func trafficRouteFrom(source map[string]any) map[string]any {
	return map[string]any{"description": "stream", "network_id": trafficRouteTunnel, "source": source}
}

func trafficRouteIP(address string, ports ...any) map[string]any {
	entry := map[string]any{"address": address}
	if len(ports) > 0 {
		entry["ports"] = ports
	}
	return entry
}

func trafficRouteNetworks(ids ...string) []any {
	out := []any{}
	for _, id := range ids {
		out = append(out, map[string]any{"id": id})
	}
	return out
}

func trafficRouteClients(macs ...string) []any {
	out := []any{}
	for _, mac := range macs {
		out = append(out, map[string]any{"mac": mac})
	}
	return out
}

func trafficRouteSteps() []wireStep {
	return []wireStep{
		{"create with nothing set", map[string]any{}},
		{"change one attribute", map[string]any{"kill_switch_enabled": true}},
		{"set every attribute", map[string]any{
			"description": "stream", "enabled": true, "kill_switch_enabled": true, "network_id": trafficRouteTunnel, "next_hop": "10.0.0.254",
			"destination": map[string]any{"domain": []any{"example.com", "example.net"}},
			"source": map[string]any{
				"networks": trafficRouteNetworks("0000000000000000000000c1", "0000000000000000000000c2"),
				"clients":  trafficRouteClients("00:11:22:33:44:55"),
			},
		}},
		{"every false", map[string]any{
			"description": "stream", "enabled": false, "kill_switch_enabled": false, "network_id": trafficRouteTunnel, "next_hop": "10.0.0.254",
			"destination": map[string]any{"domain": []any{"example.org"}},
			"source":      map[string]any{"clients": trafficRouteClients("00:11:22:33:44:55", "00:11:22:33:44:66")},
		}},
	}
}

func trafficRouteAddressSteps() []wireStep {
	return []wireStep{
		{"create", trafficRouteTo(map[string]any{"ip": []any{
			trafficRouteIP("10.20.0.1"), trafficRouteIP("10.20.1.0/24", "443", "8000-8080"), trafficRouteIP("2001:db8::1", "53"),
			trafficRouteIP("10.20.2.1-10.20.2.9"), trafficRouteIP("2001:db8::10-2001:db8::1f"),
		}})},
		{"fewer addresses, no ports", trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.1.0/24")}})},
		{"only a range", trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.2.1-10.20.2.9")}})},
	}
}

func trafficRouteToDomains(domains ...any) map[string]any {
	return trafficRouteTo(map[string]any{"domain": domains})
}

func trafficRouteToRegions(regions ...any) map[string]any {
	return trafficRouteTo(map[string]any{"region": regions})
}

func trafficRouteSwapSteps() []wireStep {
	return []wireStep{
		{"create for a domain", trafficRouteToDomains("example.com")},
		{"to a region", trafficRouteToRegions("NL")},
		{"to an address", trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.0.1", "443")}})},
		{"back to the domain", trafficRouteToDomains("example.com")},
	}
}

func trafficRouteEmptySteps() []wireStep {
	return []wireStep{
		{"create with empty strings", map[string]any{"description": "", "network_id": ""}},
		{"no domain", trafficRouteToDomains()},
		{"no region", trafficRouteToRegions()},
		{"no address", trafficRouteTo(map[string]any{"ip": []any{}})},
		{"no source", trafficRouteFrom(map[string]any{"networks": []any{}, "clients": []any{}})},
		{"empty members", merged(trafficRouteTo(map[string]any{"ip": []any{map[string]any{"address": "", "ports": []any{}}}}),
			map[string]any{"source": map[string]any{"networks": trafficRouteNetworks(""), "clients": trafficRouteClients("")}})},
	}
}

func trafficRouteSourceSteps() []wireStep {
	return []wireStep{
		{"create for a network", trafficRouteFrom(map[string]any{"networks": trafficRouteNetworks("0000000000000000000000c1")})},
		{"to clients", trafficRouteFrom(map[string]any{"clients": trafficRouteClients("00:11:22:33:44:55", "00:11:22:33:44:66")})},
		{"both", trafficRouteFrom(map[string]any{
			"networks": trafficRouteNetworks("0000000000000000000000c1"), "clients": trafficRouteClients("00:11:22:33:44:55"),
		})},
	}
}

func trafficRouteScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"traffic_route":           {steps: trafficRouteSteps()},
		"traffic_route_addresses": {steps: trafficRouteAddressSteps()},
		"traffic_route_domains": {steps: []wireStep{
			{"create", trafficRouteToDomains("example.com", "example.net")}, {"fewer", trafficRouteToDomains("example.net")},
		}},
		"traffic_route_regions": {steps: []wireStep{
			{"create", trafficRouteToRegions("NL", "DE")}, {"fewer", trafficRouteToRegions("DE")},
		}},
		"traffic_route_swap":        {steps: trafficRouteSwapSteps()},
		"traffic_route_source":      {steps: trafficRouteSourceSteps()},
		"traffic_route_empty":       {steps: trafficRouteEmptySteps()},
		"traffic_route_create_full": {steps: []wireStep{{"create", trafficRouteSteps()[2].config}}},
		"traffic_route_site": {steps: []wireStep{
			{"create in another site", map[string]any{"site": "branch", "network_id": trafficRouteTunnel}},
			{"change one attribute", map[string]any{"site": "branch", "network_id": trafficRouteTunnel, "enabled": false}},
		}},
	}
}

func TestTrafficRouteWire(t *testing.T) {
	runWireScenarios(t, "unifi_traffic_route", trafficRouteCollections, trafficRouteScenarios())
	runWireScenarios(t, "unifi_traffic_route", trafficRouteReported, map[string]wireScenario{
		"traffic_route_reported": {steps: []wireStep{
			{"create", map[string]any{}}, {"change one attribute", map[string]any{"enabled": false}},
		}},
	})
}

func TestTrafficRouteWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_traffic_route", map[string]string{
		`site=""`: "an empty site is the provider's own site, as if unset",
	}, trafficRouteScenarios())
}

func trafficRouteFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_traffic_route", trafficRouteCollections, config}
}

func TestTrafficRouteTraps(t *testing.T) {
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	full, bare := trafficRouteSteps()[2].config, map[string]any{"network_id": trafficRouteTunnel}
	domains := trafficRouteToDomains("example.com")
	runWireTraps(t, "unifi_traffic_route", trafficRouteCollections, map[string]wireTrap{
		"addresses to a domain":   {configs: pair(trafficRouteAddressSteps()[0].config, domains)},
		"domain to a region":      {configs: pair(domains, trafficRouteToRegions("NL"))},
		"networks to clients":     {configs: pair(trafficRouteSourceSteps()[0].config, trafficRouteSourceSteps()[1].config)},
		"destination removed":     {configs: pair(domains, merged(domains, map[string]any{"destination": nil}))},
		"source removed":          {configs: pair(trafficRouteSourceSteps()[0].config, trafficRouteFrom(nil))},
		"next hop removed":        {configs: pair(full, merged(full, map[string]any{"next_hop": nil}))},
		"description removed":     {configs: pair(full, merged(full, map[string]any{"description": nil}))},
		"description emptied":     {configs: pair(full, merged(full, map[string]any{"description": ""}))},
		"network emptied":         {configs: pair(bare, map[string]any{"network_id": ""})},
		"empty destination block": {configs: pair(bare, trafficRouteTo(map[string]any{}))},
		"empty source block":      {configs: pair(bare, trafficRouteFrom(map[string]any{}))},
		"no domain":               {configs: pair(domains, trafficRouteToDomains())},
		"no region":               {configs: pair(bare, trafficRouteToRegions())},
		"no address":              {configs: pair(bare, trafficRouteTo(map[string]any{"ip": []any{}}))},
		"no port":                 {configs: pair(bare, trafficRouteTo(map[string]any{"ip": []any{map[string]any{"address": "10.20.0.1", "ports": []any{}}}}))},
		"no source network":       {configs: pair(bare, trafficRouteFrom(map[string]any{"networks": []any{}}))},
		"no source client":        {configs: pair(bare, trafficRouteFrom(map[string]any{"clients": []any{}}))},
		"range before address": {configs: pair(bare, trafficRouteTo(map[string]any{"ip": []any{
			trafficRouteIP("10.20.2.1-10.20.2.9"), trafficRouteIP("10.20.0.1"),
		}}))},
		"port range before port": {configs: pair(bare, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.0.1", "8000-8080", "443")}}))},
		"range with spaces":      {configs: pair(bare, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.2.1 - 10.20.2.9")}}))},
	})
}

func TestTrafficRouteRefusals(t *testing.T) {
	for want, config := range map[string]map[string]any{
		"Invalid Port\n":               trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.0.1", "https")}}),
		"Invalid Port Range":           trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.0.1", "1-many")}}),
		"no default WAN network found": {"description": "stream"},
	} {
		collections := trafficRouteCollections()
		collections[1].docs = nil
		c := newWireController(t, collections...)
		r := newWireResource(t, c.url, "unifi_traffic_route")
		diags, _ := r.tryApply(t, r.config(t, config))
		if got := protoErrorText(diags); !strings.Contains(got, strings.TrimSpace(want)) {
			t.Errorf("got %q, want %q", got, want)
		}
		if writes := c.takeWrites(); len(writes) > 0 {
			t.Errorf("%s: sent %v", want, writes)
		}
	}
}

// The wire has no ports on a range, so sending it would route every port.
func TestTrafficRouteRefusesPortsOnARange(t *testing.T) {
	c := newWireController(t, trafficRouteCollections()...)
	r := newWireResource(t, c.url, "unifi_traffic_route")
	config := r.config(t, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.2.1-10.20.2.9", "443")}}))
	valid, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: r.typeName, Config: dynamicValue(t, r.typ, config),
	})
	if err != nil {
		t.Fatal(err)
	}
	requireDiagnostic(t, valid.Diagnostics, "Ports On An Address Range")

	// An address known only at apply gets past validation.
	planned, plan := r.plan(t, config)
	applied, err := r.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: r.typeName, PriorState: dynamicValue(t, r.typ, r.state), PlannedState: dynamicValue(t, r.typ, planned),
		Config: dynamicValue(t, r.typ, config), PlannedPrivate: plan.PlannedPrivate,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireDiagnostic(t, applied.Diagnostics, "Ports On An Address Range")
	requireNoWrites(t, c)
}

func TestTrafficRouteSubnetVersion(t *testing.T) {
	for address, want := range map[string]string{
		"10.20.1.0/24": "v4", "2001:db8::/64": "v6", "2001:db8::1": "v6", "10.20.0.1": "v4",
	} {
		c := newWireController(t, trafficRouteCollections()...)
		r := newWireResource(t, c.url, "unifi_traffic_route")
		r.apply(t, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP(address)}}))
		sent, _ := c.takeWrites()[0].Body["ip_addresses"].([]any)
		if entry, _ := sent[0].(map[string]any); entry["ip_version"] != want {
			t.Errorf("%s was sent as %v, want %s", address, entry["ip_version"], want)
		}
	}
}

func TestTrafficRouteImportThenEmptyPlan(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"every attribute": trafficRouteSteps()[2].config, "addresses": trafficRouteAddressSteps()[0].config,
		"regions": trafficRouteToRegions("NL", "DE"), "nothing": {},
	} {
		t.Run(name, func(t *testing.T) { trafficRouteFixture(config).requireImport(t, networkID) })
	}
}

// The controller replaces a route whole, so a key left out of an update is lost.
func TestTrafficRouteUnmodelledKeySurvives(t *testing.T) {
	trafficRouteFixture(trafficRouteSteps()[2].config).requireUnmodelledKeySurvives(t, map[string]any{"enabled": false})
}

func TestTrafficRouteDriftIsSeen(t *testing.T) {
	full := trafficRouteFixture(trafficRouteSteps()[2].config)
	for wire, drift := range map[string]struct {
		attribute string
		value     any
	}{
		"enabled": {"enabled", false}, "description": {"description", "other"}, "next_hop": {"next_hop", "10.0.0.253"},
		"network_id": {"network_id", trafficRouteWAN}, "domains": {"domain", []any{map[string]any{"domain": "example.org"}}},
		"target_devices": {"source", []any{map[string]any{"type": "ALL_CLIENTS"}}},
	} {
		full.requireDriftSeen(t, drift.attribute, map[string]any{wire: drift.value})
	}
	trafficRouteFixture(trafficRouteToRegions("NL", "DE")).requireDriftSeen(t, "region", map[string]any{"regions": []any{"NL"}})
	trafficRouteFixture(trafficRouteAddressSteps()[2].config).requireDriftSeen(t, "address", map[string]any{"ip_ranges": []any{
		map[string]any{"ip_start": "10.20.2.1", "ip_stop": "10.20.2.99", "ip_version": "v4"},
	}})
}

func TestTrafficRouteDroppedValueIsSeen(t *testing.T) {
	trafficRouteFixture(trafficRouteSteps()[2].config).requireDroppedValueSeen(t, "next_hop", "next_hop")
}

// A domain can carry ports of its own, which this resource has no attribute
// for.
func TestTrafficRouteKeepsDomainPorts(t *testing.T) {
	config := trafficRouteToDomains("example.com")
	col, _, r := trafficRouteFixture(config).apply(t)
	col.docs[0]["domains"] = []any{map[string]any{"domain": "example.com", "ports": []any{443}}}
	r.requireNoChanges(t, config)
	r.apply(t, trafficRouteToDomains("example.net", "example.com"))
	domains, _ := col.docs[0]["domains"].([]any)
	if domain, _ := domains[1].(map[string]any); domain["ports"] == nil {
		t.Errorf("the update left %v", domains)
	}
}
