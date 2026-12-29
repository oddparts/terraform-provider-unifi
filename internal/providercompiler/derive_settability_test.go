package providercompiler

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// settabilityInput is a Widget whose fields each meet the settability rule a
// different way. Every field is marked settability "derived"; the behaviour
// below decides each one.
func settabilityInput(t *testing.T, kind SurfaceKind, fields []any, releases ...map[string]any) fixture {
	t.Helper()
	structsDocument := map[string]any{
		"resource": map[string]any{
			"name": "unifi_widget", "struct": "Widget",
			"fields": []any{
				map[string]any{"name": "name", "type": "string"},
				map[string]any{"name": "mode", "type": "string"},
				map[string]any{"name": "port", "type": "int64"},
				map[string]any{"name": "key", "type": "string", "pointer": true},
				map[string]any{"name": "hits", "type": "int64"},
				map[string]any{"name": "half", "type": "string"},
				map[string]any{"name": "refused", "type": "string"},
				map[string]any{"name": "dropped", "type": "string"},
				map[string]any{"name": "endpoint", "type": "object", "fields": []any{
					map[string]any{"name": "zone", "type": "string"},
					map[string]any{"name": "mac", "type": "string"},
				}},
				map[string]any{"name": "links", "type": "array<object>", "fields": []any{
					map[string]any{"name": "kind", "type": "string"},
					map[string]any{"name": "secrets", "type": "array<object>", "fields": []any{
						map[string]any{"name": "id", "type": "int64"},
					}},
				}},
			},
		},
	}
	policyDocument := map[string]any{
		"format_version": 1,
		"surface_kind":   string(kind),
		"resource":       "unifi_widget",
		"description":    "",
		"fields":         fields,
		"provider_owned": []any{},
	}
	return fixture{
		Structs:  mustJSON(t, structsDocument),
		Policy:   mustJSON(t, policyDocument),
		Behavior: testBehaviorReleases(t, releases...),
	}
}

func derivedField(name string, extra map[string]any) map[string]any {
	field := map[string]any{
		"structural_name": name, "terraform_name": name, "disposition": "managed",
		"settability": "derived",
		"attribute":   map[string]any{"description": "The " + name + "."},
	}
	for key, value := range extra {
		field[key] = value
	}
	return field
}

func settabilityFields() []any {
	return []any{
		map[string]any{
			"structural_name": "name", "terraform_name": "name", "disposition": "managed",
			"attribute": map[string]any{"computed_optional_required": "required"},
		},
		derivedField("mode", nil),
		derivedField("port", nil),
		derivedField("key", nil),
		derivedField("hits", nil),
		derivedField("half", nil),
		derivedField("refused", nil),
		derivedField("dropped", nil),
		map[string]any{
			"structural_name": "endpoint", "terraform_name": "endpoint", "disposition": "managed",
			"attribute": map[string]any{"computed_optional_required": "required"},
			"fields": []any{
				map[string]any{
					"structural_name": "zone", "terraform_name": "zone", "disposition": "managed",
					"attribute": map[string]any{"computed_optional_required": "required"},
				},
				derivedField("mac", nil),
			},
		},
		map[string]any{
			"structural_name": "links", "terraform_name": "links", "disposition": "managed",
			"terraform_type": "list_nested",
			"attribute":      map[string]any{"computed_optional_required": "optional"},
			"fields": []any{
				derivedField("kind", nil),
				derivedField("secrets", map[string]any{
					"terraform_type": "list_nested",
					"fields":         []any{derivedField("id", nil)},
				}),
			},
		},
	}
}

// settabilityReleases measures mode by an accepted spelling, port by a range,
// key by a value verdict and absent_when_unset, links[].kind by a create
// refused without it on one branch -- each on both releases -- and half on
// only one. refused carries only refused spellings, and dropped only
// spellings that read back as nothing; neither is evidence.
func settabilityReleases() []map[string]any {
	release := func(version string, extra map[string]any) map[string]any {
		writes := map[string]any{
			"enums": map[string]any{
				"mode":    map[string]any{"accepted": map[string]any{"ON": "ON"}},
				"refused": map[string]any{"refused": []any{"X"}},
				"dropped": map[string]any{"accepted": map[string]any{"a": "<nil>", "B": ""}},
			},
			"ranges":                  map[string]any{"port": map[string]any{"min": 1, "max": 9}},
			"value_tried":             []any{"key"},
			"absent_when_unset":       []any{"key"},
			"required_on_create_when": map[string]any{"mode=ON": []any{"links[].kind"}},
		}
		for key, value := range extra {
			writes[key] = value
		}
		return map[string]any{"controller_version": version, "writes": map[string]any{"Widget": writes}}
	}
	return []map[string]any{
		release("10.6.109", nil),
		release("11.0.104", map[string]any{
			"enums": map[string]any{
				"mode":    map[string]any{"accepted": map[string]any{"ON": "ON"}},
				"half":    map[string]any{"accepted": map[string]any{"A": "A"}},
				"dropped": map[string]any{"accepted": map[string]any{"a": "<nil>", "B": ""}},
			},
		}),
	}
}

// specAttributes flattens a compiled specification's attributes to dotted
// paths, each with its type and decoded body.
func specAttributes(t *testing.T, spec []byte) map[string]map[string]any {
	t.Helper()
	var document struct {
		Resources []struct {
			Schema struct {
				Attributes []map[string]json.RawMessage `json:"attributes"`
			} `json:"schema"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(spec, &document); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	var walk func(prefix string, attributes []map[string]json.RawMessage)
	walk = func(prefix string, attributes []map[string]json.RawMessage) {
		for _, attribute := range attributes {
			var name string
			if err := json.Unmarshal(attribute["name"], &name); err != nil {
				t.Fatal(err)
			}
			for kind, raw := range attribute {
				if kind == "name" {
					continue
				}
				var body map[string]any
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Fatal(err)
				}
				body["type"] = kind
				out[prefix+name] = body
				var nested struct {
					Attributes   []map[string]json.RawMessage `json:"attributes"`
					NestedObject struct {
						Attributes []map[string]json.RawMessage `json:"attributes"`
					} `json:"nested_object"`
				}
				if err := json.Unmarshal(raw, &nested); err != nil {
					t.Fatal(err)
				}
				walk(prefix+name+".", nested.Attributes)
				walk(prefix+name+".", nested.NestedObject.Attributes)
			}
		}
	}
	for _, resource := range document.Resources {
		walk("", resource.Schema.Attributes)
	}
	return out
}

func planModifierDefinitions(body map[string]any) []string {
	modifiers, _ := body["plan_modifiers"].([]any)
	var out []string
	for _, modifier := range modifiers {
		custom, _ := modifier.(map[string]any)["custom"].(map[string]any)
		definition, _ := custom["schema_definition"].(string)
		out = append(out, definition)
	}
	return out
}

// Each derived field takes the disposition its evidence gives it, and the
// mapping report lists the Computed-only ones with their reason.
func TestCompileDerivesSettabilityFromEvidence(t *testing.T) {
	result, err := compileFixture(t, settabilityInput(t, ManagedResource, settabilityFields(), settabilityReleases()...))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	attributes := specAttributes(t, result.ProviderCodeSpec)
	tests := map[string]struct {
		disposition string
		modifier    string
		note        bool
	}{
		// Evidence on both releases: settable, keeping its prior value.
		"mode":       {"computed_optional", "stringplanmodifier.UseNonNullStateForUnknown()", false},
		"port":       {"computed_optional", "int64planmodifier.UseNonNullStateForUnknown()", false},
		"key":        {"computed_optional", "stringplanmodifier.UseNonNullStateForUnknown()", false},
		"links.kind": {"computed_optional", "stringplanmodifier.UseNonNullStateForUnknown()", false},
		// No evidence, or evidence on one release only: Computed-only. At the
		// top level it is never written, so it plans unknown.
		"hits":    {"computed", "", true},
		"half":    {"computed", "", true},
		"refused": {"computed", "", true},
		// Spellings the controller stores but reads back as nothing on both
		// releases: no evidence the provider can manage the field.
		"dropped": {"computed", "", true},
		// Inside an object the provider writes whole, a Computed-only member
		// keeps its prior value so the write carries it.
		"endpoint.mac": {"computed", "stringplanmodifier.UseNonNullStateForUnknown()", true},
		// Inside a list element, prior state pairs by position, so a
		// Computed-only member plans unknown and the descriptor carries it.
		"links.secrets": {"computed", "", true},
		// A member of a Computed-only object is Computed-only with it and is
		// never written, so it needs neither the note nor a modifier.
		"links.secrets.id": {"computed", "", false},
	}
	for path, want := range tests {
		t.Run(path, func(t *testing.T) {
			body, ok := attributes[path]
			if !ok {
				t.Fatalf("specification carries no attribute %q", path)
			}
			if got := body["computed_optional_required"]; got != want.disposition {
				t.Errorf("computed_optional_required = %v, want %s", got, want.disposition)
			}
			modifiers := planModifierDefinitions(body)
			switch {
			case want.modifier == "" && len(modifiers) > 0:
				t.Errorf("plan_modifiers = %v, want none", modifiers)
			case want.modifier != "" && !reflect.DeepEqual(modifiers, []string{want.modifier}):
				t.Errorf("plan_modifiers = %v, want [%s]", modifiers, want.modifier)
			}
			description, _ := body["description"].(string)
			if got := strings.HasSuffix(description, settabilityUnmeasuredNote); got != want.note {
				t.Errorf("description %q ends with the read-only note = %v, want %v", description, got, want.note)
			}
		})
	}

	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	wantRows := []omittedMapping{
		{StructuralName: "dropped", Reason: reasonSettabilityUnmeasured},
		{StructuralName: "endpoint.mac", Reason: reasonSettabilityUnmeasured},
		{StructuralName: "half", Reason: reasonSettabilityUnmeasured},
		{StructuralName: "hits", Reason: reasonSettabilityUnmeasured},
		{StructuralName: "links.secrets", Reason: reasonSettabilityUnmeasured},
		{StructuralName: "refused", Reason: reasonSettabilityUnmeasured},
	}
	if !reflect.DeepEqual(report.ComputedOnly, wantRows) {
		t.Errorf("computed_only =\n%+v\nwant\n%+v", report.ComputedOnly, wantRows)
	}
}

// A release that no longer serves the type says nothing about it: its missing
// evidence does not make a field Computed-only.
func TestCompileSettabilityIgnoresAReleaseThatDoesNotServeTheType(t *testing.T) {
	releases := settabilityReleases()
	releases[1] = map[string]any{
		"controller_version": "11.0.104",
		"writes":             map[string]any{"Widget": map[string]any{"not_served": "known-good create refused"}},
	}
	result, err := compileFixture(t, settabilityInput(t, ManagedResource, settabilityFields(), releases...))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if got := specAttributes(t, result.ProviderCodeSpec)["port"]["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("port = %v, want computed_optional from the one serving release", got)
	}
}

// The policy may not decide what the derivation decides, nor ask for it where
// nothing is written.
func TestCompileRefusesAHandDecisionOnADerivedField(t *testing.T) {
	tests := map[string]struct {
		kind  SurfaceKind
		field map[string]any
		want  string
	}{
		"hand disposition": {
			kind: ManagedResource,
			field: derivedField("mode", map[string]any{
				"attribute": map[string]any{"computed_optional_required": "optional"},
			}),
			want: `hand-sets "computed_optional_required"`,
		},
		"hand plan modifier": {
			kind: ManagedResource,
			field: derivedField("mode", map[string]any{
				"attribute": map[string]any{"plan_modifiers": []any{}},
			}),
			want: `hand-sets "plan_modifiers"`,
		},
		"unknown value": {
			kind:  ManagedResource,
			field: derivedField("mode", map[string]any{"settability": "settable"}),
			want:  `declares settability "settable"`,
		},
		"omitted": {
			kind:  ManagedResource,
			field: derivedField("mode", map[string]any{"disposition": "omitted"}),
			want:  `has disposition "omitted"`,
		},
		"data source": {
			kind:  DataSource,
			field: derivedField("mode", nil),
			want:  "has nothing to write",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fields := []any{
				map[string]any{
					"structural_name": "name", "terraform_name": "name", "disposition": "managed",
					"attribute": map[string]any{"computed_optional_required": "required"},
				},
				test.field,
			}
			_, err := compileFixture(t, settabilityInput(t, test.kind, fields, settabilityReleases()...))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Compile() error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

// setReadOnly gives each release its own ReadOnly list, oldest first.
func setReadOnly(releases []behaviorRelease, perRelease ...[]string) {
	for i, paths := range perRelease {
		releases[i].facts.ReadOnly = map[string][]string{"Widget": paths}
	}
}

// go-unifi's ReadOnly outranks write evidence: a field it lists on any
// serving release is Computed-only, says why, and is reported as read_only
// with the releases named when not all of them list it.
func TestCompileServesAReadOnlyFieldComputedOnly(t *testing.T) {
	input := settabilityInput(t, ManagedResource, settabilityFields(), settabilityReleases()...)
	setReadOnly(input.Behavior, []string{"hits"}, []string{"hits", "mode"})
	result, err := compileFixture(t, input)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	attributes := specAttributes(t, result.ProviderCodeSpec)
	for _, name := range []string{"mode", "hits"} {
		body := attributes[name]
		if body["computed_optional_required"] != "computed" {
			t.Errorf("%s is %v, want computed: go-unifi lists it read-only", name, body["computed_optional_required"])
		}
		if description, _ := body["description"].(string); !strings.HasSuffix(description, readOnlyNote) {
			t.Errorf("%s description = %q, want it to end with the read-only note", name, description)
		}
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	rows := map[string]omittedMapping{}
	for _, row := range report.ComputedOnly {
		rows[row.StructuralName] = row
	}
	if want := (omittedMapping{StructuralName: "hits", Reason: reasonReadOnly}); !reflect.DeepEqual(rows["hits"], want) {
		t.Errorf("hits row = %+v, want %+v", rows["hits"], want)
	}
	want := omittedMapping{StructuralName: "mode", Reason: reasonReadOnly, Releases: []string{"11.0.104"}}
	if !reflect.DeepEqual(rows["mode"], want) {
		t.Errorf("mode row = %+v, want %+v", rows["mode"], want)
	}
	if rows["half"].Reason != reasonSettabilityUnmeasured {
		t.Errorf("half row = %+v, want the unmeasured reason kept where ReadOnly says nothing", rows["half"])
	}
}

func TestCompileRefusesAHandWritableReadOnlyField(t *testing.T) {
	input := settabilityInput(t, ManagedResource, settabilityFields(), settabilityReleases()...)
	setReadOnly(input.Behavior, nil, []string{"name"})
	_, err := compileFixture(t, input)
	if err == nil || !strings.Contains(err.Error(), "unifi_widget.name") || !strings.Contains(err.Error(), "read-only on 11.0.104") {
		t.Fatalf("Compile() error = %v, want a refusal naming the field and the release", err)
	}
}
