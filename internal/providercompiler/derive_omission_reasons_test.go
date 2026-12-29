package providercompiler

import (
	"encoding/json"
	"reflect"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

// release builds one decoded behaviour release for the reason derivation.
func release(name string, facts behaviorFacts) behaviorRelease {
	return behaviorRelease{release: name, facts: facts}
}

// widgetOwner is a synthetic SDK type with one field per reason the tests
// exercise. Only the structural facts live here; the behaviour facts come
// from each test's releases.
func widgetOwner() meta.ResourceMeta {
	return leadStruct("Widget", []meta.FieldMeta{
		{Wire: "_id", Type: "string", Embedded: "BaseSetting"},
		{Wire: "site_id", Type: "string", Envelope: true},
		{Wire: "added", Type: "string", Since: "11.0.104"},
		{Wire: "removed", Type: "string", Until: "11.0.104"},
		{Wire: "plain", Type: "string"},
		{Wire: "dns", Type: "object", Fields: []meta.FieldMeta{
			{Wire: "domain", Type: "string"},
			{Wire: "setting_preference", Type: "string"},
		}},
	}...).Lead
}

// widgetFacts is a release whose every family names Widget, so each test can
// check one field against a fully populated artifact.
func widgetFacts() behaviorFacts {
	return behaviorFacts{
		Discarded: map[string][]string{"Widget": {"dropped"}},
		ReadOnly:  map[string][]string{"Widget": {"status"}},
		Ownership: map[string]map[string][]string{"Widget": {
			"setting_preference":     {"owned"},
			"dns.setting_preference": {"domain"},
		}},
		Writes: map[string]behaviorWrites{"Widget": {
			Branches: []string{"purpose=corporate", "purpose=guest", "purpose=wan"},
			AppliesWhen: map[string][]string{
				"nowhere":   {},
				"wan_only":  {"purpose=wan"},
				"all":       {"purpose=corporate", "purpose=guest", "purpose=wan"},
				"populated": {"purpose=corporate", "purpose=guest", "purpose=wan"},
			},
			RefusedEverywhere: []string{"refused"},
			ControllerPopulates: map[string][]string{
				"purpose=guest": {"populated"},
				"purpose=wan":   {"populated"},
			},
		}},
	}
}

func TestDeriveOmissionReasonGivesEachPublishedFactItsReason(t *testing.T) {
	both := []behaviorRelease{release("10.6.109", widgetFacts()), release("11.0.104", widgetFacts())}
	tests := map[string]omittedMapping{
		"_id":        {Reason: reasonEnvelope, Detail: "BaseSetting"},
		"site_id":    {Reason: reasonEnvelope},
		"added":      {Reason: reasonAbsentOnRelease, Releases: []string{"10.6.109"}},
		"removed":    {Reason: reasonAbsentOnRelease, Releases: []string{"11.0.104"}},
		"dropped":    {Reason: reasonDiscarded},
		"owned":      {Reason: reasonOwnedByPreference, Detail: "setting_preference"},
		"status":     {Reason: reasonReadOnly},
		"dns.domain": {Reason: reasonOwnedByPreference, Detail: "dns.setting_preference"},
		"nowhere":    {Reason: reasonStoredOnNoBranch},
		"refused":    {Reason: reasonRefusedOnEveryBranch},
		"wan_only":   {Reason: reasonStoredOnSomeBranches, Branches: []string{"purpose=wan"}},
		"populated":  {Reason: reasonControllerPopulates, Branches: []string{"purpose=guest", "purpose=wan"}},
		// Stored on every branch: a fact about the field, but not one that
		// explains leaving it out.
		"all":                    {Reason: reasonUnmeasured},
		"plain":                  {Reason: reasonUnmeasured},
		"dns.setting_preference": {Reason: reasonUnmeasured},
	}
	for path, want := range tests {
		t.Run(path, func(t *testing.T) {
			if got := deriveOmissionReason(widgetOwner(), path, both); !reflect.DeepEqual(got, want) {
				t.Errorf("deriveOmissionReason(%q) = %+v, want %+v", path, got, want)
			}
		})
	}
}

// A release that publishes no fact family for the type, or an artifact that
// does not exist at all, leaves the field unmeasured rather than guessing.
func TestDeriveOmissionReasonUsesNoFactTheArtifactLacks(t *testing.T) {
	tests := map[string][]behaviorRelease{
		"no artifact":           nil,
		"empty release":         {release("10.6.109", behaviorFacts{})},
		"another type measured": {release("10.6.109", behaviorFacts{Discarded: map[string][]string{"Gadget": {"dropped"}}})},
	}
	for name, releases := range tests {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{"dropped", "owned", "nowhere", "wan_only"} {
				got := deriveOmissionReason(widgetOwner(), path, releases)
				if got.Reason != reasonUnmeasured {
					t.Errorf("deriveOmissionReason(%q) = %+v, want unmeasured", path, got)
				}
			}
		})
	}
	// The structural facts need no artifact.
	if got := deriveOmissionReason(widgetOwner(), "_id", nil); got.Reason != reasonEnvelope {
		t.Errorf("deriveOmissionReason(_id) with no artifact = %+v, want envelope", got)
	}
}

// When the releases disagree the reason names the release it holds on, and a
// fact that holds on every release beats one that holds on only some.
func TestDeriveOmissionReasonNamesTheReleaseWhereReleasesDisagree(t *testing.T) {
	floor := behaviorFacts{
		Discarded: map[string][]string{"Widget": {"field"}},
		Writes: map[string]behaviorWrites{"Widget": {
			Branches:    []string{"purpose=corporate", "purpose=wan"},
			AppliesWhen: map[string][]string{"field": {"purpose=wan"}, "other": {"purpose=wan"}},
		}},
	}
	current := behaviorFacts{
		Discarded: map[string][]string{"Widget": {}},
		Writes: map[string]behaviorWrites{"Widget": {
			Branches:    []string{"purpose=corporate", "purpose=guest", "purpose=wan"},
			AppliesWhen: map[string][]string{"field": {"purpose=guest", "purpose=wan"}},
		}},
	}
	owner := leadStruct("Widget").Lead
	releases := []behaviorRelease{release("10.6.109", floor), release("11.0.104", current)}

	// discarded holds only on 10.6.109, but stored_on_some_branches holds on
	// both: the fact that holds everywhere wins, with the wider branch set.
	got := deriveOmissionReason(owner, "field", releases)
	want := omittedMapping{Reason: reasonStoredOnSomeBranches, Branches: []string{"purpose=guest", "purpose=wan"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("field = %+v, want %+v", got, want)
	}

	// Only 10.6.109 measured "other", so the reason holds there alone and
	// says so.
	got = deriveOmissionReason(owner, "other", releases)
	want = omittedMapping{Reason: reasonStoredOnSomeBranches, Branches: []string{"purpose=wan"}, Releases: []string{"10.6.109"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("other = %+v, want %+v", got, want)
	}
}

// A release that does not serve the type says nothing about its fields, so a
// fact measured on the one release that does serve it holds everywhere it can.
func TestDeriveOmissionReasonIgnoresReleasesThatDoNotServeTheType(t *testing.T) {
	discarded := behaviorFacts{Discarded: map[string][]string{"Widget": {"field"}}}
	notServed := behaviorFacts{Writes: map[string]behaviorWrites{"Widget": {NotServed: "404 api.err.NotFound"}}}

	owner := leadStruct("Widget").Lead
	got := deriveOmissionReason(owner, "field", []behaviorRelease{release("10.6.109", discarded), release("11.0.104", notServed)})
	if want := (omittedMapping{Reason: reasonDiscarded}); !reflect.DeepEqual(got, want) {
		t.Errorf("with a not_served release = %+v, want %+v", got, want)
	}

	retired := meta.ResourceMeta{GoType: "Widget", Name: "Widget", Until: "11.0.104"}
	got = deriveOmissionReason(retired, "field", []behaviorRelease{release("10.6.109", discarded), release("11.0.104", behaviorFacts{})})
	if want := (omittedMapping{Reason: reasonDiscarded}); !reflect.DeepEqual(got, want) {
		t.Errorf("with the type retired by its lifecycle = %+v, want %+v", got, want)
	}
}

// The behaviour artifact keys a settings section by its schema resource
// (SettingUsg), not its Go type name (Usg).
func TestDeriveOmissionReasonKeysTheArtifactBySchemaResource(t *testing.T) {
	facts := behaviorFacts{Discarded: map[string][]string{"SettingUsg": {"field"}, "Usg": {}}}
	owner := meta.ResourceMeta{GoType: "Usg", Name: "SettingUsg"}
	if got := deriveOmissionReason(owner, "field", []behaviorRelease{release("11.0.104", facts)}); got.Reason != reasonDiscarded {
		t.Errorf("deriveOmissionReason() = %+v, want discarded through the schema resource", got)
	}
}

func TestCompareReleases(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"10.6.109", "11.0.104", -1},
		{"11.0.104", "10.6.109", 1},
		{"11.0.104", "11.0.104", 0},
		{"10.6.9", "10.6.109", -1},
		{"11.0", "11.0.1", -1},
	}
	for _, test := range tests {
		if got := compareReleases(test.a, test.b); got != test.want {
			t.Errorf("compareReleases(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
		}
	}
}

// omissionInput is a two-struct surface: a lead Widget and a companion
// Gadget, with omitted fields of each kind the report must carry, including a
// member omitted inside an exposed object and a companion field keyed by its
// schema resource.
func omissionInput(t *testing.T, kind SurfaceKind) fixture {
	t.Helper()
	structsDocument := map[string]any{
		"resource": map[string]any{
			"name": "unifi_widget", "struct": "Widget",
			"fields": []any{
				map[string]any{"name": "_id", "type": "string", "embedded_from": "BaseSetting"},
				map[string]any{"name": "added", "type": "string", "lifecycle": map[string]any{"since": "11.0.104"}},
				map[string]any{"name": "dropped", "type": "string"},
				map[string]any{"name": "name", "type": "string"},
				map[string]any{"name": "nested", "type": "object", "fields": []any{
					map[string]any{"name": "kept", "type": "string"},
					map[string]any{"name": "lost", "type": "string"},
				}},
				map[string]any{"name": "plain", "type": "string"},
			},
		},
		"companions": []any{map[string]any{
			"struct": "Gadget", "schema_resource": "SettingGadget",
			"fields": []any{map[string]any{"name": "owned", "type": "string"}},
		}},
	}
	policyDocument := map[string]any{
		"format_version": 1,
		"surface_kind":   string(kind),
		"resource":       "unifi_widget",
		"description":    "",
		"fields": []any{
			map[string]any{
				"structural_name": "name", "terraform_name": "name", "disposition": "managed",
				"attribute": map[string]any{"computed_optional_required": "optional"},
			},
			map[string]any{
				"structural_name": "nested", "terraform_name": "nested", "disposition": "managed",
				"terraform_type": "single_nested",
				"attribute":      map[string]any{"computed_optional_required": "optional"},
				"fields": []any{
					map[string]any{
						"structural_name": "kept", "terraform_name": "kept", "disposition": "managed",
						"attribute": map[string]any{"computed_optional_required": "optional"},
					},
					map[string]any{"structural_name": "lost", "terraform_name": "lost", "disposition": "omitted"},
				},
			},
		},
		"omitted":        []any{"_id", "added", "dropped", "plain", "Gadget.owned"},
		"provider_owned": []any{},
	}
	behavior := testBehaviorReleases(t,
		map[string]any{
			"controller_version": "10.6.109",
			"discarded":          map[string]any{"Widget": []any{"dropped"}},
			"ownership":          map[string]any{"SettingGadget": map[string]any{"setting_preference": []any{"owned"}}},
		},
		map[string]any{
			"controller_version": "11.0.104",
			"discarded":          map[string]any{"Widget": []any{}},
			"ownership":          map[string]any{"SettingGadget": map[string]any{"setting_preference": []any{"owned"}}},
		},
	)
	return fixture{
		Structs:  mustJSON(t, structsDocument),
		Policy:   mustJSON(t, policyDocument),
		Behavior: behavior,
	}
}

// The mapping report gives every omitted field its derived reason and counts
// them by reason; no omitted field is left out.
func TestCompileReportsAReasonForEveryOmittedField(t *testing.T) {
	want := []omittedMapping{
		{StructuralName: "Gadget.owned", Reason: reasonOwnedByPreference, Detail: "setting_preference"},
		{StructuralName: "_id", Reason: reasonEnvelope, Detail: "BaseSetting"},
		{StructuralName: "added", Reason: reasonAbsentOnRelease, Releases: []string{"10.6.109"}},
		{StructuralName: "dropped", Reason: reasonDiscarded, Releases: []string{"10.6.109"}},
		{StructuralName: "nested.lost", Reason: reasonUnmeasured},
		{StructuralName: "plain", Reason: reasonUnmeasured},
	}
	for _, kind := range []SurfaceKind{ManagedResource, DataSource} {
		t.Run(string(kind), func(t *testing.T) {
			result, err := compileFixture(t, omissionInput(t, kind))
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			var report mappingReport
			if err := json.Unmarshal(result.MappingReport, &report); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(report.Omitted, want) {
				t.Errorf("omitted =\n%+v\nwant\n%+v", report.Omitted, want)
			}
			wantCounts := map[string]int{
				reasonAbsentOnRelease: 1, reasonDiscarded: 1, reasonEnvelope: 1,
				reasonOwnedByPreference: 1, reasonUnmeasured: 2,
			}
			if !reflect.DeepEqual(report.OmittedReasons, wantCounts) {
				t.Errorf("omitted_reasons = %v, want %v", report.OmittedReasons, wantCounts)
			}
			for _, field := range report.Fields {
				if field.Disposition == "omitted" {
					t.Errorf("fields still carries omitted row %q", field.StructuralName)
				}
			}
		})
	}
}

// Two compiles of the same input write the same report, byte for byte.
func TestCompileWritesOmissionReasonsDeterministically(t *testing.T) {
	first, err := compileFixture(t, omissionInput(t, ManagedResource))
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, err := compileFixture(t, omissionInput(t, ManagedResource))
		if err != nil {
			t.Fatal(err)
		}
		if string(again.MappingReport) != string(first.MappingReport) {
			t.Fatalf("mapping report differs between identical compiles:\n%s\n---\n%s",
				first.MappingReport, again.MappingReport)
		}
	}
}

// On a surface whose lead struct is the polymorphic Network, a field no fact
// explains is reported as not known to belong to that kind of network. A field
// a fact does explain keeps that reason, and a companion's unmeasured field is
// not the networkconf's to qualify.
func TestNetworkSurfaceReportsUnmeasuredAsBelongsUnmeasured(t *testing.T) {
	source := leadStruct(polymorphicNetworkStruct,
		meta.FieldMeta{Wire: "plain", Type: "string"}, meta.FieldMeta{Wire: "dropped", Type: "string"})
	source.Companions = []meta.ResourceMeta{leadStruct("Gadget", meta.FieldMeta{Wire: "loose", Type: "string"}).Lead}
	releases := []behaviorRelease{{
		release: "11.0.104",
		facts:   behaviorFacts{Discarded: map[string][]string{polymorphicNetworkStruct: {"dropped"}}},
	}}
	got, err := deriveOmissionReasons([]string{"plain", "dropped", "Gadget.loose"}, source, nil, releases)
	if err != nil {
		t.Fatal(err)
	}
	want := []omittedMapping{
		{StructuralName: "Gadget.loose", Reason: reasonUnmeasured},
		{StructuralName: "dropped", Reason: reasonDiscarded},
		{StructuralName: "plain", Reason: reasonBelongsUnmeasured},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deriveOmissionReasons() =\n%+v\nwant\n%+v", got, want)
	}

	source.Lead = leadStruct("Widget", source.Lead.Fields...).Lead
	if got, _ := deriveOmissionReasons([]string{"plain"}, source, nil, nil); got[0].Reason != reasonUnmeasured {
		t.Errorf("a non-network surface reports %q, want %q", got[0].Reason, reasonUnmeasured)
	}
}
