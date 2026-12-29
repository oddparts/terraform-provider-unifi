package providercompiler

import (
	"encoding/json"
	"testing"
)

// leadSettingRelease measures probe_field, the settings lead's one field, by
// an accepted spelling filed under sdkType.
func leadSettingRelease(version, sdkType string) map[string]any {
	return map[string]any{
		"controller_version": version,
		"writes": map[string]any{
			sdkType: map[string]any{
				"enums": map[string]any{"probe_field": map[string]any{"accepted": map[string]any{"A": "A"}}},
			},
		},
	}
}

// go-unifi files settings.Usg's facts under SettingUsg, the schema resource
// its wire contract gives the struct. A derived lead field measured there is
// settable.
func TestCompileDerivesALeadSettingFromItsSchemaResource(t *testing.T) {
	result, err := compileFixture(t, storedSectionInput(t, derivedSectionMembers(),
		leadSettingRelease("10.6.109", "SettingUsg"), leadSettingRelease("11.1.61", "SettingUsg")))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if got := specAttributes(t, result.ProviderCodeSpec)["probe_field"]["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("probe_field = %v, want computed_optional", got)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	for _, row := range report.ComputedOnly {
		if row.StructuralName == "probe_field" {
			t.Errorf("probe_field is computed_only (%s), want settable", row.Reason)
		}
	}
}

// A struct the SDK publishes nothing for, under either name, is no
// measurement rather than a wrong name: it compiles, and a derived field
// reads as unmeasured.
func TestCompileServesAStructWithNoFactsAsUnmeasured(t *testing.T) {
	result, err := compileFixture(t, storedSectionInput(t, derivedSectionMembers(),
		map[string]any{"controller_version": "10.6.109", "writes": map[string]any{}}))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range report.ComputedOnly {
		if row.StructuralName == "probe_field" && row.Reason == reasonSettabilityUnmeasured {
			found = true
		}
	}
	if !found {
		t.Errorf("computed_only = %+v, want probe_field settability unmeasured", report.ComputedOnly)
	}
}
