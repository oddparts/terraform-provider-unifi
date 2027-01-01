package providercompiler

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// unifi_global_config_network derives every attribute's settability, and the
// pinned SDK publishes no write evidence for GlobalConfigNetwork, so today
// each is Computed-only. These compile the committed policy and real struct
// against synthetic behaviour to show what a later SDK's measurements do
// without a provider change.

func globalConfigNetworkInput(t *testing.T, releases ...map[string]any) fixture {
	t.Helper()
	return globalConfigNetworkInputWith(t, nil, releases...)
}

func globalConfigNetworkInputWith(t *testing.T, reports map[string][]byte, releases ...map[string]any) fixture {
	t.Helper()
	sdk, err := LoadSDK()
	if err != nil {
		t.Fatal(err)
	}
	return fixture{
		SDK:            sdk,
		Policy:         readTestFile(t, "../../provider-codegen/policy/global_config_network.json"),
		Behavior:       testBehaviorReleases(t, releases...),
		MappingReports: reports,
	}
}

// mdnsMeasured is a release whose record run stored and read back every
// spelling of mdns_enabled_for, the shape go-unifi's measurement publishes.
func mdnsMeasured(version string) map[string]any {
	return mdnsRelease(version, nil, nil)
}

// mdnsRelease is mdnsMeasured with further GlobalConfigNetwork write families
// and further types' writes.
func mdnsRelease(version string, families, otherTypes map[string]any) map[string]any {
	global := map[string]any{
		"enums": map[string]any{"mdns_enabled_for": map[string]any{
			"accepted": map[string]any{"all": "all", "some": "some", "none": "none"},
		}},
	}
	for family, facts := range families {
		global[family] = facts
	}
	writes := map[string]any{"GlobalConfigNetwork": global}
	for name, typeWrites := range otherTypes {
		writes[name] = typeWrites
	}
	return map[string]any{"controller_version": version, "writes": writes}
}

func unmeasured(version string) map[string]any {
	return map[string]any{"controller_version": version, "writes": map[string]any{}}
}

func compileGlobalConfigNetwork(t *testing.T, releases ...map[string]any) (map[string]map[string]any, []string) {
	t.Helper()
	result, err := compileFixture(t, globalConfigNetworkInput(t, releases...))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	var computedOnly []string
	for _, row := range report.ComputedOnly {
		computedOnly = append(computedOnly, row.StructuralName)
	}
	return specAttributes(t, result.ProviderCodeSpec), computedOnly
}

func TestGlobalConfigNetworkMdnsBecomesSettableWithEvidence(t *testing.T) {
	attributes, computedOnly := compileGlobalConfigNetwork(t,
		mdnsMeasured("10.6.109"), mdnsMeasured("11.0.104"))

	mdns := attributes["mdns_enabled_for"]
	if mdns == nil {
		t.Fatal("specification carries no mdns_enabled_for")
	}
	if got := mdns["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed_optional", got)
	}
	if got := planModifierDefinitions(mdns); !slices.Equal(got,
		[]string{"stringplanmodifier.UseNonNullStateForUnknown()"}) {
		t.Errorf("mdns_enabled_for plan_modifiers = %v, want it to keep its prior value", got)
	}
	if description, _ := mdns["description"].(string); strings.Contains(description, settabilityUnmeasuredNote) {
		t.Errorf("mdns_enabled_for still says it is read-only: %q", description)
	}
	if slices.Contains(computedOnly, "mdns_enabled_for") {
		t.Errorf("computed_only still lists mdns_enabled_for: %v", computedOnly)
	}

	// Evidence for one field says nothing about its neighbour.
	if got := attributes["mdns_enabled_for_network_ids"]["computed_optional_required"]; got != "computed" {
		t.Errorf("mdns_enabled_for_network_ids computed_optional_required = %v, want computed", got)
	}
	if !slices.Contains(computedOnly, "mdns_enabled_for_network_ids") {
		t.Errorf("computed_only = %v, want mdns_enabled_for_network_ids listed", computedOnly)
	}
}

// One configuration has to work against every release the SDK serves, so
// evidence on one release alone leaves the field read-only. Without this the
// test above could pass on a compiler that ignored the release rule.
func TestGlobalConfigNetworkMdnsStaysReadOnlyWithoutEvidenceEverywhere(t *testing.T) {
	for name, releases := range map[string][]map[string]any{
		"no release measured":  {unmeasured("10.6.109"), unmeasured("11.0.104")},
		"one release measured": {unmeasured("10.6.109"), mdnsMeasured("11.0.104")},
	} {
		t.Run(name, func(t *testing.T) {
			attributes, computedOnly := compileGlobalConfigNetwork(t, releases...)
			mdns := attributes["mdns_enabled_for"]
			if got := mdns["computed_optional_required"]; got != "computed" {
				t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed", got)
			}
			if description, _ := mdns["description"].(string); !strings.HasSuffix(description, settabilityUnmeasuredNote) {
				t.Errorf("mdns_enabled_for description %q does not say why it is read-only", description)
			}
			if !slices.Contains(computedOnly, "mdns_enabled_for") {
				t.Errorf("computed_only = %v, want mdns_enabled_for listed", computedOnly)
			}
		})
	}
}

// mdnsSideEffects is go-unifi's measured one-way effect of writing
// mdns_enabled_for: v1's mdns setting and the LAN network's fields move too.
const mdnsSideEffects = "SettingMdns.enabled_for,Network.mdns_enabled,Network.setting_preference"

// mdnsMeasuredWith is mdnsMeasured plus one mirrors or side_effects fact for
// mdns_enabled_for.
func mdnsMeasuredWith(version, family, value string) map[string]any {
	return mdnsRelease(version, map[string]any{family: map[string]any{"mdns_enabled_for": value}}, nil)
}

// realNetworkWriters builds the shared_writes the network and wan surfaces
// would publish for the fields mdnsSideEffects names, from their committed
// policies and mapping reports: a field counts only where the real policy
// maps it settable. It fails if unifi_network.multicast_dns is not among
// them, so the tests below keep exercising the incumbent they claim to.
func realNetworkWriters(t *testing.T) (map[string][]byte, []string) {
	t.Helper()
	sdk, err := LoadSDK()
	if err != nil {
		t.Fatal(err)
	}
	reports := map[string][]byte{}
	var writers []string
	for _, prefix := range []string{"network", "wan"} {
		policyBytes := readTestFile(t, "../../provider-codegen/policy/"+prefix+".json")
		compiled, err := Compile(CompileInput{Policy: policyBytes, SDK: sdk})
		if err != nil {
			t.Fatal(err)
		}
		var report struct {
			Resource  string `json:"resource"`
			SDKStruct string `json:"sdk_struct"`
			Fields    []struct {
				StructuralName string `json:"structural_name"`
				TerraformName  string `json:"terraform_name"`
			} `json:"fields"`
		}
		if err := json.Unmarshal(compiled.MappingReport, &report); err != nil {
			t.Fatal(err)
		}
		var rules policy
		if err := json.Unmarshal(policyBytes, &rules); err != nil {
			t.Fatal(err)
		}
		if err := applyPolicyDefaults(&rules, projection{}); err != nil {
			t.Fatal(err)
		}
		mapped := map[string]string{}
		for _, field := range report.Fields {
			mapped[field.StructuralName] = field.TerraformName
		}
		var shared []sharedWrite
		for _, field := range rules.Fields {
			if field.StructuralName != "mdns_enabled" && field.StructuralName != "setting_preference" {
				continue
			}
			settable, err := settableBody(field.Attribute)
			if err != nil {
				t.Fatal(err)
			}
			if _, served := mapped[field.StructuralName]; !served || field.Disposition != "managed" || !settable {
				continue
			}
			shared = append(shared, sharedWrite{
				Field: report.SDKStruct + "." + field.StructuralName, Attribute: mapped[field.StructuralName],
			})
			writers = append(writers, report.Resource+"."+mapped[field.StructuralName])
		}
		reports[prefix+".mapping.json"] = mustJSON(t, map[string]any{
			"resource": report.Resource, "shared_writes": shared,
		})
	}
	if !slices.Contains(writers, "unifi_network.multicast_dns") {
		t.Fatalf("the real policies map %v settable, not unifi_network.multicast_dns", writers)
	}
	slices.Sort(writers)
	return reports, writers
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func compileGlobalConfigNetworkWith(t *testing.T, reports map[string][]byte, releases ...map[string]any) (map[string]map[string]any, mappingReport) {
	t.Helper()
	result, err := compileFixture(t, globalConfigNetworkInputWith(t, reports, releases...))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	return specAttributes(t, result.ProviderCodeSpec), report
}

func mdnsRow(report mappingReport) (omittedMapping, bool) {
	for _, row := range report.ComputedOnly {
		if row.StructuralName == "mdns_enabled_for" {
			return row, true
		}
	}
	return omittedMapping{}, false
}

// Writing mdns_enabled_for also changes unifi_network's mdns and
// setting_preference fields, which the network resources already manage. The
// evidence alone would make it settable; the side effect keeps it read-only.
func TestGlobalConfigNetworkMdnsStaysReadOnlyWhileAnotherResourceWritesItsEffects(t *testing.T) {
	reports, writers := realNetworkWriters(t)
	attributes, report := compileGlobalConfigNetworkWith(t, reports,
		mdnsMeasuredWith("10.6.109", "side_effects", mdnsSideEffects),
		mdnsMeasuredWith("11.0.104", "side_effects", mdnsSideEffects))

	mdns := attributes["mdns_enabled_for"]
	if got := mdns["computed_optional_required"]; got != "computed" {
		t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed", got)
	}
	if got := planModifierDefinitions(mdns); len(got) != 0 {
		t.Errorf("mdns_enabled_for plan_modifiers = %v, want none: it is never written", got)
	}
	description, _ := mdns["description"].(string)
	if !strings.HasSuffix(description, oneWriterNote(writers)) || !strings.Contains(description, "unifi_network.multicast_dns") {
		t.Errorf("mdns_enabled_for description = %q, want it to name unifi_network.multicast_dns", description)
	}
	row, listed := mdnsRow(report)
	if !listed || row.Reason != reasonOneWriter {
		t.Fatalf("computed_only row for mdns_enabled_for = %+v (listed %v), want reason %s", row, listed, reasonOneWriter)
	}
	// SettingMdns.enabled_for is not mapped settable anywhere, so it is no
	// incumbent and is not named.
	if want := []string{"Network.mdns_enabled", "Network.setting_preference"}; !slices.Equal(row.Targets, want) {
		t.Errorf("targets = %v, want %v", row.Targets, want)
	}
	if !slices.Equal(row.ManagedBy, writers) {
		t.Errorf("managed_by = %v, want %v", row.ManagedBy, writers)
	}
	if len(report.SharedWrites) != 0 {
		t.Errorf("shared_writes = %v, want none: a Computed-only field writes nothing", report.SharedWrites)
	}
}

// The control for the test above: the same evidence and the same incumbents,
// but go-unifi saying the write moved nothing elsewhere. Without it the test
// above could pass on a compiler that never served the field settable.
func TestGlobalConfigNetworkMdnsBecomesSettableWhenItsWriteMovesNothingElse(t *testing.T) {
	reports, _ := realNetworkWriters(t)
	for _, family := range []string{"side_effects", "mirrors"} {
		t.Run(family, func(t *testing.T) {
			attributes, report := compileGlobalConfigNetworkWith(t, reports,
				mdnsMeasuredWith("10.6.109", family, "none"),
				mdnsMeasuredWith("11.0.104", family, "none"))
			if got := attributes["mdns_enabled_for"]["computed_optional_required"]; got != "computed_optional" {
				t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed_optional", got)
			}
			if row, listed := mdnsRow(report); listed {
				t.Errorf("computed_only still lists mdns_enabled_for: %+v", row)
			}
		})
	}
}

// A mirror shares one stored value both ways; it constrains exactly as a
// one-way side effect does.
func TestGlobalConfigNetworkMirrorConstrainsLikeASideEffect(t *testing.T) {
	reports, _ := realNetworkWriters(t)
	compile := func(family string) (map[string]any, omittedMapping) {
		attributes, report := compileGlobalConfigNetworkWith(t, reports,
			mdnsMeasuredWith("10.6.109", family, mdnsSideEffects),
			mdnsMeasuredWith("11.0.104", family, mdnsSideEffects))
		row, _ := mdnsRow(report)
		return attributes["mdns_enabled_for"], row
	}
	sideEffect, sideEffectRow := compile("side_effects")
	mirror, mirrorRow := compile("mirrors")
	if !reflect.DeepEqual(mirror, sideEffect) {
		t.Errorf("mirrors serves %v, side_effects %v", mirror, sideEffect)
	}
	if !reflect.DeepEqual(mirrorRow, sideEffectRow) || mirrorRow.Reason != reasonOneWriter {
		t.Errorf("mirrors reports %+v, side_effects %+v", mirrorRow, sideEffectRow)
	}
}

// One configuration has to work against every serving release, so targets
// union across them: a side effect measured on one release constrains even
// where the other says "none".
func TestGlobalConfigNetworkSideEffectOnOneReleaseConstrains(t *testing.T) {
	reports, _ := realNetworkWriters(t)
	attributes, _ := compileGlobalConfigNetworkWith(t, reports,
		mdnsMeasuredWith("10.6.109", "side_effects", "none"),
		mdnsMeasuredWith("11.0.104", "side_effects", "Network.mdns_enabled"))
	if got := attributes["mdns_enabled_for"]["computed_optional_required"]; got != "computed" {
		t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed", got)
	}
}
