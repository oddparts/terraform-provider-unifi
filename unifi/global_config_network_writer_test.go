package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"oddparts.dev/go-unifi/meta"
	"oddparts.dev/terraform-provider-unifi/internal/providercompiler"
)

// unifi_global_config_network's fields may store the same controller value
// as unifi_setting's sections or unifi_network's fields. The compiler keeps a
// field Computed-only while its write would change a value another resource
// writes, but it can only do that for fields go-unifi has published
// side_effects for. Until the pinned SDK publishes them for
// GlobalConfigNetwork on every serving release, a regeneration that made one
// of these settable could give one value two writers, so every attribute
// stays Computed-only. Once the fact is published the compiler's rule
// governs, and this checks its outcome from the committed bytes: each
// settable field is one the fact covers, and no value it reaches is written
// by an attribute another mapping report records. A go generate pass that
// compiled this surface before the other writer's report had changed fails
// here until the next pass settles it.

// globalConfigNetworkFacts is what go-unifi publishes about where a write of
// each GlobalConfigNetwork field lands.
type globalConfigNetworkFacts struct {
	// covered lists, per release serving the type, the fields its
	// side_effects cover.
	covered map[string][]string
	// targets unions, per field, what mirrors and side_effects name on any
	// serving release, "none" dropped.
	targets map[string][]string
	// published is set when every serving release carries side_effects.
	published bool
}

// globalConfigNetworkSideEffects reads the fact from the type's description.
func globalConfigNetworkSideEffects(r meta.ResourceMeta) globalConfigNetworkFacts {
	facts := globalConfigNetworkFacts{covered: map[string][]string{}, targets: map[string][]string{}, published: true}
	for _, release := range meta.ReleaseNames {
		if slices.ContainsFunc(r.Measured, func(m meta.ResourceMeasured) bool {
			return m.Releases.Has(release) && m.NotServed != ""
		}) {
			continue
		}
		for _, field := range r.Fields {
			for _, m := range field.Measured {
				if !m.Releases.Has(release) {
					continue
				}
				if m.SideEffects != "" {
					facts.covered[release] = append(facts.covered[release], field.Wire)
				}
				for _, value := range []string{m.Mirrors, m.SideEffects} {
					if value == "" || value == "none" {
						continue
					}
					for _, target := range strings.Split(value, ",") {
						if target = strings.TrimSpace(target); !slices.Contains(facts.targets[field.Wire], target) {
							facts.targets[field.Wire] = append(facts.targets[field.Wire], target)
						}
					}
				}
			}
		}
		facts.published = facts.published && len(facts.covered[release]) > 0
	}
	facts.published = facts.published && len(facts.covered) > 0
	return facts
}

var compiledPolicyMappings = sync.OnceValues(func() (map[string][]byte, error) {
	sdk, err := providercompiler.LoadSDK()
	if err != nil {
		return nil, err
	}
	paths, err := filepath.Glob(filepath.Join("..", "provider-codegen", "policy", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	policies := make(map[string][]byte, len(paths))
	var prefixes []string
	for _, path := range paths {
		if filepath.Base(path) == "resource-decisions.json" {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		prefix := strings.TrimSuffix(filepath.Base(path), ".json")
		prefixes = append(prefixes, prefix)
		policies[prefix] = raw
	}
	if len(prefixes) == 0 {
		return nil, fmt.Errorf("no policy files found")
	}
	reports := map[string][]byte{}
	for range 4 {
		next := maps.Clone(reports)
		for _, prefix := range prefixes {
			res, err := providercompiler.Compile(providercompiler.CompileInput{
				Policy:         policies[prefix],
				SDK:            sdk,
				MappingReports: next,
			})
			if err != nil {
				return nil, fmt.Errorf("%s: %w", prefix, err)
			}
			if len(res.MappingReport) > 0 {
				next[prefix+".mapping.json"] = res.MappingReport
			}
			if prefix == "setting" {
				for section, data := range res.GroupingMappingReports {
					next["setting_"+section+".mapping.json"] = data
				}
			}
		}
		if maps.EqualFunc(next, reports, bytes.Equal) {
			return next, nil
		}
		reports = next
	}
	return nil, fmt.Errorf("mapping reports did not settle")
})

func compiledMappings(t *testing.T) map[string][]byte {
	t.Helper()
	reports, err := compiledPolicyMappings()
	if err != nil {
		t.Fatalf("compile policy mappings: %v", err)
	}
	return reports
}

// otherWriters reads every compiled mapping report's shared_writes but
// unifi_global_config_network's own, keyed by the value written.
func otherWriters(t *testing.T) map[string][]string {
	t.Helper()
	reports := compiledMappings(t)
	writers := map[string][]string{}
	for name, raw := range reports {
		var report struct {
			Resource     string `json:"resource"`
			SharedWrites []struct {
				Field     string `json:"field"`
				Attribute string `json:"attribute"`
			} `json:"shared_writes"`
		}
		if err := json.Unmarshal(raw, &report); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if report.Resource == "unifi_global_config_network" {
			continue
		}
		for _, write := range report.SharedWrites {
			writers[write.Field] = append(writers[write.Field], report.Resource+"."+write.Attribute)
		}
	}
	return writers
}

// globalConfigNetworkWriterFindings is the guard: settable names the
// attributes served settable, by wire field.
func globalConfigNetworkWriterFindings(settable []string, facts globalConfigNetworkFacts, writers map[string][]string) []string {
	var findings []string
	for _, field := range settable {
		if !facts.published {
			findings = append(findings, fmt.Sprintf("unifi_global_config_network.%s became settable, but go-unifi "+
				"has not published side_effects for GlobalConfigNetwork on every serving release, so nothing "+
				"shows another resource does not write the same value", field))
			continue
		}
		for _, target := range facts.targets[field] {
			if len(writers[target]) > 0 {
				findings = append(findings, fmt.Sprintf("unifi_global_config_network.%s is settable, but writing "+
					"it also changes %s, which %s writes", field, target, strings.Join(writers[target], ", ")))
			}
		}
		releases := make([]string, 0, len(facts.covered))
		for release := range facts.covered {
			releases = append(releases, release)
		}
		sort.Strings(releases)
		for _, release := range releases {
			if !slices.Contains(facts.covered[release], field) {
				findings = append(findings, fmt.Sprintf("unifi_global_config_network.%s is settable, but "+
					"go-unifi publishes no side_effects for it on %s", field, release))
			}
		}
	}
	return findings
}

func TestGlobalConfigNetworkHasOneWriterPerValue(t *testing.T) {
	index := slices.IndexFunc(meta.Resources, func(r meta.ResourceMeta) bool { return r.Name == "GlobalConfigNetwork" })
	if index < 0 {
		t.Fatal("go-unifi describes no GlobalConfigNetwork")
	}
	facts := globalConfigNetworkSideEffects(meta.Resources[index])
	var mapping struct {
		Fields []struct {
			StructuralName string `json:"structural_name"`
			TerraformName  string `json:"terraform_name"`
		} `json:"fields"`
	}
	report, ok := compiledMappings(t)["global_config_network.mapping.json"]
	if !ok {
		t.Fatal("missing compiled mapping report for global_config_network")
	}
	if err := json.Unmarshal(report, &mapping); err != nil {
		t.Fatal(err)
	}
	wires := map[string]string{}
	for _, field := range mapping.Fields {
		wires[field.TerraformName] = field.StructuralName
	}

	resp := &fwresource.SchemaResponse{}
	newGlobalConfigNetworkKitResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	providerOwned := map[string]bool{"id": true, "site": true, "timeouts": true}
	checked := 0
	var settable []string
	for name, attr := range resp.Schema.Attributes {
		if providerOwned[name] {
			continue
		}
		checked++
		if attr.IsOptional() || attr.IsRequired() {
			wire, mapped := wires[name]
			if !mapped {
				t.Errorf("unifi_global_config_network.%s is settable but its mapping report does not map it", name)
				continue
			}
			settable = append(settable, wire)
		}
	}
	if checked == 0 {
		t.Fatal("unifi_global_config_network has no derived attributes; this test checked nothing")
	}
	sort.Strings(settable)
	for _, finding := range globalConfigNetworkWriterFindings(settable, facts, otherWriters(t)) {
		t.Error(finding)
	}
	t.Logf("side_effects published: %v; %d attributes checked, %d settable", facts.published, checked, len(settable))
}

// The guard must be shown firing, or one that never fires looks the same as
// one that holds.
func TestGlobalConfigNetworkWriterGuardFires(t *testing.T) {
	both := map[string][]string{"10.6.109": {"mdns_enabled_for"}, "11.0.104": {"mdns_enabled_for"}}
	published := globalConfigNetworkFacts{covered: both, published: true}
	reaching := globalConfigNetworkFacts{
		covered: both, published: true,
		targets: map[string][]string{"mdns_enabled_for": {"Network.mdns_enabled"}},
	}
	written := map[string][]string{"Network.mdns_enabled": {"unifi_network.multicast_dns"}}
	tests := map[string]struct {
		settable []string
		facts    globalConfigNetworkFacts
		writers  map[string][]string
		want     string
	}{
		"settable before the fact":  {[]string{"mdns_enabled_for"}, globalConfigNetworkFacts{}, nil, "has not published side_effects"},
		"read-only before the fact": {nil, globalConfigNetworkFacts{}, nil, ""},
		"settable with the fact":    {[]string{"mdns_enabled_for"}, published, written, ""},
		"settable outside the fact": {[]string{"igmp_snooping_for"}, published, nil, "no side_effects for it on 10.6.109"},
		"fact on one release only": {
			[]string{"mdns_enabled_for"},
			globalConfigNetworkFacts{covered: map[string][]string{"10.6.109": {"mdns_enabled_for"}, "11.0.104": nil}, published: true},
			nil, "no side_effects for it on 11.0.104",
		},
		"settable beside the value's writer": {
			[]string{"mdns_enabled_for"}, reaching, written, "which unifi_network.multicast_dns writes",
		},
		"reaching a value nobody else writes": {[]string{"mdns_enabled_for"}, reaching, nil, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			findings := strings.Join(globalConfigNetworkWriterFindings(test.settable, test.facts, test.writers), "\n")
			if test.want == "" && findings != "" || test.want != "" && !strings.Contains(findings, test.want) {
				t.Errorf("findings = %q, want one containing %q", findings, test.want)
			}
		})
	}
}

// The lift is automatic, so reading the fact has to be shown both ways too.
func TestGlobalConfigNetworkSideEffectsDetection(t *testing.T) {
	const older, newer, both = meta.Releases(1), meta.Releases(2), meta.Releases(3)
	measured := func(releases meta.Releases) []meta.FieldMeta {
		return []meta.FieldMeta{{Wire: "mdns_enabled_for", Measured: []meta.Measured{
			{Releases: releases, SideEffects: "Network.mdns_enabled"},
		}}}
	}
	tests := map[string]struct {
		resource meta.ResourceMeta
		want     bool
	}{
		"published on every release": {meta.ResourceMeta{Fields: measured(both)}, true},
		"absent, as on today's SDK":  {meta.ResourceMeta{}, false},
		"on one release only":        {meta.ResourceMeta{Fields: measured(newer)}, false},
		"mirrors without side_effects": {meta.ResourceMeta{Fields: []meta.FieldMeta{
			{Wire: "mdns_enabled_for", Measured: []meta.Measured{{Releases: both, Mirrors: "none"}}},
		}}, false},
		"a release that does not serve the type": {meta.ResourceMeta{
			Measured: []meta.ResourceMeasured{{Releases: older, NotServed: "404"}},
			Fields:   measured(newer),
		}, true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			facts := globalConfigNetworkSideEffects(test.resource)
			if facts.published != test.want {
				t.Errorf("published = %v, want %v (covered %v)", facts.published, test.want, facts.covered)
			}
		})
	}
}

// A mirror and a side effect both reach a value another resource may write,
// so the guard reads both; "none" reaches nothing.
func TestGlobalConfigNetworkFactsUnionMirrorsAndSideEffects(t *testing.T) {
	facts := globalConfigNetworkSideEffects(meta.ResourceMeta{Fields: []meta.FieldMeta{
		{Wire: "default_security_posture", Measured: []meta.Measured{
			{Releases: 1, Mirrors: "SettingGlobalNetwork.default_security_posture"}, {Releases: 2, Mirrors: "none"},
		}},
		{Wire: "mdns_enabled_for", Measured: []meta.Measured{
			{Releases: 1, SideEffects: "SettingMdns.enabled_for,Network.mdns_enabled"}, {Releases: 2, SideEffects: "none"},
		}},
		{Wire: "igmp_snooping_for", Measured: []meta.Measured{{Releases: 2, SideEffects: "none"}}},
	}})
	want := map[string][]string{
		"default_security_posture": {"SettingGlobalNetwork.default_security_posture"},
		"mdns_enabled_for":         {"SettingMdns.enabled_for", "Network.mdns_enabled"},
	}
	if !reflect.DeepEqual(facts.targets, want) {
		t.Errorf("targets = %v, want %v", facts.targets, want)
	}
}
