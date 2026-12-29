package unifi

import (
	"strings"
	"testing"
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

const (
	trafficRouteKeepsRemoved = "removing an optional attribute leaves its value on the controller"
	trafficRouteKeepsKind    = "swapping one kind of destination for another sends both, and an address or a region outranks the new one"
	trafficRouteEmptyIsNull  = "an empty string, list or block reads back as null, so the next plan sets it again"
	trafficRouteReordered    = "addresses read back before ranges and ports before port ranges, whatever the configuration says"
	trafficRouteRangeSpaces  = "spaces around the hyphen of a range are lost, so the next plan sets them again"
	trafficRouteRangePorts   = "ports of an address range are never sent"
)

func trafficRouteScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"traffic_route":           {trafficRouteSteps(), map[string]string{"every false": trafficRouteKeepsRemoved}},
		"traffic_route_addresses": {steps: trafficRouteAddressSteps()},
		"traffic_route_domains": {steps: []wireStep{
			{"create", trafficRouteToDomains("example.com", "example.net")}, {"fewer", trafficRouteToDomains("example.net")},
		}},
		"traffic_route_regions": {steps: []wireStep{
			{"create", trafficRouteToRegions("NL", "DE")}, {"fewer", trafficRouteToRegions("DE")},
		}},
		"traffic_route_swap": {trafficRouteSwapSteps(), map[string]string{
			"to a region": trafficRouteKeepsKind, "to an address": trafficRouteKeepsKind, "back to the domain": trafficRouteKeepsKind,
		}},
		"traffic_route_source": {trafficRouteSourceSteps(), map[string]string{"to clients": trafficRouteKeepsRemoved}},
		"traffic_route_empty": {trafficRouteEmptySteps(), map[string]string{
			"create with empty strings": trafficRouteEmptyIsNull, "no domain": trafficRouteEmptyIsNull, "no region": trafficRouteEmptyIsNull,
			"no address": trafficRouteEmptyIsNull, "no source": trafficRouteEmptyIsNull, "empty members": trafficRouteEmptyIsNull,
		}},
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
		"addresses to a domain":   {trafficRouteKeepsKind, pair(trafficRouteAddressSteps()[0].config, domains)},
		"domain to a region":      {trafficRouteKeepsKind, pair(domains, trafficRouteToRegions("NL"))},
		"networks to clients":     {trafficRouteKeepsRemoved, pair(trafficRouteSourceSteps()[0].config, trafficRouteSourceSteps()[1].config)},
		"destination removed":     {trafficRouteKeepsRemoved, pair(domains, merged(domains, map[string]any{"destination": nil}))},
		"source removed":          {trafficRouteKeepsRemoved, pair(trafficRouteSourceSteps()[0].config, trafficRouteFrom(nil))},
		"next hop removed":        {trafficRouteKeepsRemoved, pair(full, merged(full, map[string]any{"next_hop": nil}))},
		"description removed":     {trafficRouteKeepsRemoved, pair(full, merged(full, map[string]any{"description": nil}))},
		"description emptied":     {trafficRouteEmptyIsNull, pair(full, merged(full, map[string]any{"description": ""}))},
		"network emptied":         {trafficRouteEmptyIsNull, pair(bare, map[string]any{"network_id": ""})},
		"empty destination block": {trafficRouteEmptyIsNull, pair(bare, trafficRouteTo(map[string]any{}))},
		"empty source block":      {trafficRouteEmptyIsNull, pair(bare, trafficRouteFrom(map[string]any{}))},
		"no domain":               {trafficRouteEmptyIsNull, pair(domains, trafficRouteToDomains())},
		"no region":               {trafficRouteEmptyIsNull, pair(bare, trafficRouteToRegions())},
		"no address":              {trafficRouteEmptyIsNull, pair(bare, trafficRouteTo(map[string]any{"ip": []any{}}))},
		"no port":                 {trafficRouteEmptyIsNull, pair(bare, trafficRouteTo(map[string]any{"ip": []any{map[string]any{"address": "10.20.0.1", "ports": []any{}}}}))},
		"no source network":       {trafficRouteEmptyIsNull, pair(bare, trafficRouteFrom(map[string]any{"networks": []any{}}))},
		"no source client":        {trafficRouteEmptyIsNull, pair(bare, trafficRouteFrom(map[string]any{"clients": []any{}}))},
		"range before address": {trafficRouteReordered, pair(bare, trafficRouteTo(map[string]any{"ip": []any{
			trafficRouteIP("10.20.2.1-10.20.2.9"), trafficRouteIP("10.20.0.1"),
		}}))},
		"port range before port": {trafficRouteReordered, pair(bare, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.0.1", "8000-8080", "443")}}))},
		"range with spaces":      {trafficRouteRangeSpaces, pair(bare, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.2.1 - 10.20.2.9")}}))},
		"range with ports":       {trafficRouteRangePorts, pair(bare, trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.2.1-10.20.2.9", "443")}}))},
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
	skipKnown(t, "any update rewrites the domains without the ports they carry on the controller")
	config := trafficRouteToDomains("example.com")
	col, _, r := trafficRouteFixture(config).apply(t)
	col.docs[0]["domains"] = []any{map[string]any{"domain": "example.com", "ports": []any{443}}}
	r.requireNoChanges(t, config)
	r.apply(t, merged(config, map[string]any{"enabled": false}))
	domains, _ := col.docs[0]["domains"].([]any)
	if domain, _ := domains[0].(map[string]any); domain["ports"] == nil {
		t.Errorf("the update left %v", domains)
	}
}
