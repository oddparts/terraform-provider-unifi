package providercompiler

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// storedSectionInput is a settings surface: a lead Usg struct with one
// derived field, and a GlobalNetwork section whose members are named in
// members, each a policy member body.
func storedSectionInput(t *testing.T, members []any, releases ...map[string]any) fixture {
	t.Helper()
	return fixture{
		Structs: mustJSON(t, map[string]any{
			"resource": map[string]any{
				"name": "unifi_setting", "struct": "Usg", "schema_resource": "SettingUsg",
				"fields": []any{map[string]any{"name": "probe_field", "type": "string"}},
			},
			"companions": []any{map[string]any{
				"struct": "GlobalNetwork", "schema_resource": "SettingGlobalNetwork",
				"fields": []any{
					map[string]any{"name": "posture", "type": "string"},
					map[string]any{"name": "mode", "type": "string"},
					map[string]any{"name": "reshaped", "type": "string"},
				},
			}},
		}),
		Policy: mustJSON(t, map[string]any{
			"format_version": 1,
			"surface_kind":   string(ManagedResource),
			"resource":       "unifi_setting",
			"description":    "",
			"fields":         []any{derivedField("probe_field", nil)},
			"groupings": []any{map[string]any{
				"terraform_name": "global_network", "terraform_type": "single_nested",
				"attribute": map[string]any{"computed_optional_required": "computed_optional"},
				"members":   members,
			}},
			"provider_owned": []any{},
		}),
		Behavior: testBehaviorReleases(t, releases...),
	}
}

func sectionMember(name string, attribute map[string]any, derived bool) map[string]any {
	member := map[string]any{
		"structural_name": name, "structural_source": "GlobalNetwork",
		"terraform_name": name, "disposition": "managed", "attribute": attribute,
	}
	if derived {
		member["settability"] = settabilityDerived
	}
	return member
}

func derivedSectionMembers() []any {
	return []any{
		sectionMember("posture", map[string]any{"description": "The posture."}, true),
		sectionMember("mode", map[string]any{"description": "The mode."}, true),
		sectionMember("reshaped", map[string]any{"description": "The reshaped."}, true),
	}
}

// storedRelease measures every field by an accepted spelling, so each would
// be settable on evidence alone, and records stored_when_written outcomes:
// posture refused, mode stored, reshaped accepted but not stored as sent.
// The lead struct's probe_field is refused too, with a placeholder value.
func storedRelease(version, postureOutcome string) map[string]any {
	accepted := map[string]any{"accepted": map[string]any{"A": "A"}}
	stored := map[string]any{
		"mode":     `stored`,
		"reshaped": `accepted, not stored as sent`,
	}
	if postureOutcome != "" {
		stored["posture"] = postureOutcome
	}
	return map[string]any{
		"controller_version": version,
		"writes": map[string]any{
			// The lead's evidence is keyed by its schema resource, as a
			// section's is.
			"SettingUsg": map[string]any{
				"enums":               map[string]any{"probe_field": accepted},
				"stored_when_written": map[string]any{"probe_field": `refused 400 no`},
			},
			"SettingGlobalNetwork": map[string]any{
				"enums":               map[string]any{"posture": accepted, "mode": accepted, "reshaped": accepted},
				"stored_when_written": stored,
			},
		},
	}
}

const postureRefused = `refused 400 api.err.Invalid`

// A section member go-unifi measured refused is Computed-only, quoting the
// verdict, whatever other evidence says. "stored" and "accepted, not stored
// as sent" leave a member to its evidence, and the lead struct's refusals,
// written with a placeholder, are not read at all.
func TestCompileServesARefusedSectionWriteComputed(t *testing.T) {
	result, err := compileFixture(t, storedSectionInput(t, derivedSectionMembers(),
		storedRelease("10.6.109", postureRefused), storedRelease("11.1.61", postureRefused)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	attributes := specAttributes(t, result.ProviderCodeSpec)
	for path, want := range map[string]string{
		"global_network.posture":  "computed",
		"global_network.mode":     "computed_optional",
		"global_network.reshaped": "computed_optional",
		"probe_field":             "computed_optional",
	} {
		if got := attributes[path]["computed_optional_required"]; got != want {
			t.Errorf("%s = %v, want %s", path, got, want)
		}
	}
	description, _ := attributes["global_network.posture"]["description"].(string)
	if !strings.HasSuffix(description, refusedNote("refused 400 api.err.Invalid")) {
		t.Errorf("posture description %q does not quote the verdict", description)
	}

	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	wantRows := []omittedMapping{{
		StructuralName: "GlobalNetwork.posture", Reason: reasonRefusedWhenWritten,
		Detail: "refused 400 api.err.Invalid",
	}}
	if !reflect.DeepEqual(report.ComputedOnly, wantRows) {
		t.Errorf("computed_only = %+v, want %+v", report.ComputedOnly, wantRows)
	}
	var section mappingReport
	if err := json.Unmarshal(result.GroupingMappingReports["global_network"], &section); err != nil {
		t.Fatal(err)
	}
	wantSection := []omittedMapping{{
		StructuralName: "posture", Reason: reasonRefusedWhenWritten, Detail: "refused 400 api.err.Invalid",
	}}
	if !reflect.DeepEqual(section.ComputedOnly, wantSection) {
		t.Errorf("section computed_only = %+v, want %+v", section.ComputedOnly, wantSection)
	}
}

// The control: with no refusal recorded, the same member is settable on
// its evidence, so the refusal above is what made it Computed-only.
func TestCompileSettlesASectionMemberOnEvidenceWithoutARefusal(t *testing.T) {
	result, err := compileFixture(t, storedSectionInput(t, derivedSectionMembers(),
		storedRelease("10.6.109", ""), storedRelease("11.1.61", `stored`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if got := specAttributes(t, result.ProviderCodeSpec)["global_network.posture"]["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("posture = %v, want computed_optional", got)
	}
}

// One serving release refusing is enough, and the report names it.
func TestCompileNamesTheReleaseThatRefusedASectionWrite(t *testing.T) {
	result, err := compileFixture(t, storedSectionInput(t, derivedSectionMembers(),
		storedRelease("10.6.109", postureRefused), storedRelease("11.1.61", `stored`)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.ComputedOnly) != 1 || !reflect.DeepEqual(report.ComputedOnly[0].Releases, []string{"10.6.109"}) {
		t.Errorf("computed_only = %+v, want posture refused on 10.6.109 only", report.ComputedOnly)
	}
}

// A section member the policy declares settable by hand is refused at
// compile once go-unifi measures its write refused; derived, it compiles.
func TestCompileRefusesAHandSettableSectionMemberTheControllerRefuses(t *testing.T) {
	members := []any{
		sectionMember("posture", map[string]any{"computed_optional_required": "computed_optional"}, false),
		sectionMember("mode", map[string]any{"computed_optional_required": "computed_optional"}, false),
		sectionMember("reshaped", map[string]any{"computed_optional_required": "computed_optional"}, false),
	}
	_, err := compileFixture(t, storedSectionInput(t, members,
		storedRelease("10.6.109", postureRefused), storedRelease("11.1.61", postureRefused)))
	if err == nil || !strings.Contains(err.Error(), "global_network.posture is declared computed_optional") ||
		!strings.Contains(err.Error(), "refused 400 api.err.Invalid") {
		t.Fatalf("Compile() error = %v, want the hand-settable posture refused, quoting the verdict", err)
	}
	if _, err := compileFixture(t, storedSectionInput(t, members,
		storedRelease("10.6.109", ""), storedRelease("11.1.61", ""))); err != nil {
		t.Errorf("Compile() with no refusal recorded = %v, want the hand decision to stand", err)
	}
}
