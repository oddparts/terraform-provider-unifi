package providercompiler

import (
	"slices"
	"strings"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

// rangeInput is a Widget with a ranged field of every shape the derivation
// tells apart. fields replaces the policy's field list when non-nil, and
// constraints adds a constraint to the named top-level field.
func rangeInput(t *testing.T, kind SurfaceKind, fields []any, constraints map[string]any, releases ...map[string]any) fixture {
	t.Helper()
	structFields := []map[string]any{
		{"name": "name", "type": "string"},
		{"name": "port", "type": "int64"},
		{"name": "index", "type": "int64"},
		{"name": "label", "type": "string"},
		{"name": "counts", "type": "array<int64>"},
		{"name": "hidden", "type": "int64"},
		{"name": "endpoint", "type": "object", "fields": []any{
			map[string]any{"name": "port", "type": "int64"},
		}},
		{"name": "links", "type": "array<object>", "fields": []any{
			map[string]any{"name": "weight", "type": "int64"},
		}},
	}
	for _, field := range structFields {
		name, _ := field["name"].(string)
		if constraint, ok := constraints[name]; ok {
			field["constraint"] = constraint
		}
	}
	if fields == nil {
		fields = rangeFields(nil)
	}
	return fixture{
		Structs: mustJSON(t, map[string]any{
			"resource": map[string]any{"name": "unifi_widget", "struct": "Widget", "fields": structFields},
		}),
		Policy: mustJSON(t, map[string]any{
			"format_version": 1,
			"surface_kind":   string(kind),
			"resource":       "unifi_widget",
			"description":    "",
			"fields":         fields,
			"provider_owned": []any{},
		}),
		Behavior: testBehaviorReleases(t, releases...),
	}
}

func rangeField(name string, extra map[string]any) map[string]any {
	field := map[string]any{
		"structural_name": name, "terraform_name": name, "disposition": "managed",
		"attribute": map[string]any{"computed_optional_required": "optional"},
	}
	for key, value := range extra {
		field[key] = value
	}
	return field
}

// rangeFields is the Widget policy; overrides replaces a top-level field by
// structural name.
func rangeFields(overrides map[string]map[string]any) []any {
	fields := []map[string]any{
		rangeField("name", map[string]any{"attribute": map[string]any{"computed_optional_required": "required"}}),
		rangeField("port", nil),
		rangeField("index", nil),
		rangeField("label", nil),
		rangeField("counts", map[string]any{
			"terraform_type": "list",
			"attribute": map[string]any{
				"computed_optional_required": "optional",
				"element_type":               map[string]any{"int64": map[string]any{}},
			},
		}),
		{"structural_name": "hidden", "disposition": "omitted"},
		rangeField("endpoint", map[string]any{"fields": []any{rangeField("port", nil)}}),
		rangeField("links", map[string]any{
			"terraform_type": "list_nested",
			"fields":         []any{rangeField("weight", nil)},
		}),
	}
	out := make([]any, len(fields))
	for i, field := range fields {
		out[i] = field
		if name, _ := field["structural_name"].(string); overrides[name] != nil {
			out[i] = overrides[name]
		}
	}
	return out
}

func rangeRelease(version string, ranges map[string]any, extra map[string]any) map[string]any {
	writes := map[string]any{"ranges": ranges}
	for key, value := range extra {
		writes[key] = value
	}
	return map[string]any{"controller_version": version, "writes": map[string]any{"Widget": writes}}
}

func span(minimum, maximum int64) map[string]any {
	return map[string]any{"min": minimum, "max": maximum}
}

// validatorDefinitions lists an attribute's validator expressions.
func validatorDefinitions(body map[string]any) []string {
	validators, _ := body["validators"].([]any)
	var out []string
	for _, validator := range validators {
		custom, _ := validator.(map[string]any)["custom"].(map[string]any)
		definition, _ := custom["schema_definition"].(string)
		out = append(out, definition)
	}
	return out
}

func noticeMentioning(notices []string, parts ...string) bool {
	return slices.ContainsFunc(notices, func(notice string) bool {
		for _, part := range parts {
			if !strings.Contains(notice, part) {
				return false
			}
		}
		return true
	})
}

// A number field ranged on both releases takes the span both accept, at the
// top level and inside an object or a list element. A string field gets a
// notice instead of a validator, as do a collection, a field one release
// publishes no range for, and a range whose field policy omits.
func TestCompileDerivesRangeValidatorsFromEveryServingRelease(t *testing.T) {
	shared := map[string]any{
		"label":          span(1, 65535),
		"counts":         span(1, 9),
		"hidden":         span(0, 5),
		"endpoint.port":  span(0, 65535),
		"links[].weight": span(0, 100),
		"port":           span(0, 65535),
		"index":          span(0, 10),
	}
	newer := map[string]any{}
	for path, bounds := range shared {
		newer[path] = bounds
	}
	newer["port"] = span(1, 70000)
	newer["endpoint.port"] = span(10, 20)
	newer["links[].weight"] = span(5, 200)
	delete(newer, "index")

	result, err := compileFixture(t, rangeInput(t, ManagedResource, nil, nil,
		rangeRelease("10.6.109", shared, nil),
		rangeRelease("11.0.104", newer, nil),
	))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	attributes := specAttributes(t, result.ProviderCodeSpec)
	want := map[string][]string{
		"port":          {"int64validator.Between(1, 65535)"},
		"endpoint.port": {"int64validator.Between(10, 20)"},
		"links.weight":  {"int64validator.Between(5, 100)"},
		"index":         nil,
		"label":         nil,
		"counts":        nil,
		"name":          nil,
		"endpoint":      nil,
		"links":         nil,
	}
	for path, definitions := range want {
		body, ok := attributes[path]
		if !ok {
			t.Fatalf("specification has no attribute %q", path)
		}
		if got := validatorDefinitions(body); !slices.Equal(got, definitions) {
			t.Errorf("%s validators = %q, want %q", path, got, definitions)
		}
	}
	for _, notice := range [][]string{
		{"unifi_widget.label", "is a string", "80,443"},
		{"unifi_widget.counts", "collection"},
		{"unifi_widget", `"index"`, "10.6.109", "not 11.0.104"},
		{"unifi_widget", `"hidden"`, "not a managed attribute"},
	} {
		if !noticeMentioning(result.Notices, notice...) {
			t.Errorf("no notice mentions %q; notices:\n%s", notice, strings.Join(result.Notices, "\n"))
		}
	}
}

// A release that no longer serves the type says nothing about its fields, so
// it neither narrows the span nor withholds the validator.
func TestCompileRangeIgnoresAReleaseThatDoesNotServeTheType(t *testing.T) {
	result, err := compileFixture(t, rangeInput(t, ManagedResource, nil, nil,
		rangeRelease("10.6.109", map[string]any{"port": span(0, 65535)}, nil),
		rangeRelease("11.0.104", nil, map[string]any{"not_served": "known-good create refused"}),
	))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	got := validatorDefinitions(specAttributes(t, result.ProviderCodeSpec)["port"])
	if want := []string{"int64validator.Between(0, 65535)"}; !slices.Equal(got, want) {
		t.Fatalf("port validators = %q, want %q", got, want)
	}
	if noticeMentioning(result.Notices, `"port"`) {
		t.Errorf("a notice names port, though every serving release ranges it:\n%s", strings.Join(result.Notices, "\n"))
	}
}

// A data source plans nothing, so it gets no validator from a range.
func TestCompileRangeLeavesADataSourceAlone(t *testing.T) {
	fields := []any{
		rangeField("name", map[string]any{"attribute": map[string]any{"computed_optional_required": "computed"}}),
		rangeField("port", map[string]any{"attribute": map[string]any{"computed_optional_required": "computed"}}),
	}
	input := rangeInput(t, DataSource, fields, nil,
		rangeRelease("10.6.109", map[string]any{"port": span(0, 65535)}, nil))
	input.Policy = []byte(strings.Replace(string(input.Policy), `"fields":[`,
		`"omitted":["index","label","counts","hidden","endpoint","links"],"fields":[`, 1))
	result, err := compileFixture(t, input)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if got := validatorDefinitions(specAttributes(t, result.ProviderCodeSpec)["port"]); len(got) > 0 {
		t.Fatalf("data source port validators = %q, want none", got)
	}
}

// One attribute never carries two range validators: a hand Between is
// refused, a constraint-derived Between with the same bounds stands alone,
// one with different bounds is refused, and "validators": "none" keeps its
// exception.
func TestCompileRangeNeverDuplicatesABetween(t *testing.T) {
	release := rangeRelease("10.6.109", map[string]any{"port": span(0, 65535)}, nil)
	handBetween := rangeField("port", map[string]any{"attribute": map[string]any{
		"computed_optional_required": "optional",
		"validators": []any{map[string]any{"custom": map[string]any{
			"imports":           []any{map[string]any{"path": "github.com/hashicorp/terraform-plugin-framework-validators/int64validator"}},
			"schema_definition": "int64validator.Between(0, 65535)",
		}}},
	}})

	t.Run("hand Between", func(t *testing.T) {
		_, err := compileFixture(t, rangeInput(t, ManagedResource, rangeFields(map[string]map[string]any{"port": handBetween}), nil, release))
		if err == nil || !strings.Contains(err.Error(), "hand-transcribes a Between validator") {
			t.Fatalf("Compile() error = %v, want the hand Between refused", err)
		}
	})
	t.Run("constraint Between with the same bounds", func(t *testing.T) {
		constraints := map[string]any{"port": map[string]any{"HasBounds": true, "min": 0, "max": 65535}}
		result, err := compileFixture(t, rangeInput(t, ManagedResource, nil, constraints, release))
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		got := validatorDefinitions(specAttributes(t, result.ProviderCodeSpec)["port"])
		if want := []string{"int64validator.Between(0, 65535)"}; !slices.Equal(got, want) {
			t.Fatalf("port validators = %q, want %q", got, want)
		}
	})
	t.Run("constraint Between with other bounds", func(t *testing.T) {
		constraints := map[string]any{"port": map[string]any{"HasBounds": true, "min": 1, "max": 65535}}
		_, err := compileFixture(t, rangeInput(t, ManagedResource, nil, constraints, release))
		if err == nil || !strings.Contains(err.Error(), "disagree on the bounds") {
			t.Fatalf("Compile() error = %v, want the disagreement refused", err)
		}
	})
	t.Run("validators none", func(t *testing.T) {
		none := rangeField("port", map[string]any{"attribute": map[string]any{
			"computed_optional_required": "optional", "validators": "none",
		}})
		result, err := compileFixture(t, rangeInput(t, ManagedResource, rangeFields(map[string]map[string]any{"port": none}), nil, release))
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		if got := validatorDefinitions(specAttributes(t, result.ProviderCodeSpec)["port"]); len(got) > 0 {
			t.Fatalf("port validators = %q, want none", got)
		}
	})
}

func TestBehaviorRangesRefusesWhatItCannotModel(t *testing.T) {
	sourceFields := map[string]meta.FieldMeta{"port": {Wire: "port", Type: "int64"}}
	source := leadStruct("Widget")
	tests := map[string]struct {
		releases []map[string]any
		want     string
	}{
		"unobserved path": {
			releases: []map[string]any{rangeRelease("10.6.109", map[string]any{"gone": span(0, 1)}, nil)},
			want:     "does not observe that field",
		},
		"inverted bounds": {
			releases: []map[string]any{rangeRelease("10.6.109", map[string]any{"port": span(9, 1)}, nil)},
			want:     "exceeds its maximum",
		},
		"no overlap": {
			releases: []map[string]any{
				rangeRelease("10.6.109", map[string]any{"port": span(0, 10)}, nil),
				rangeRelease("11.0.104", map[string]any{"port": span(20, 30)}, nil),
			},
			want: "do not overlap",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, _, err := behaviorRanges(testBehaviorReleases(t, test.releases...), ManagedResource, "unifi_widget", source, sourceFields)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("behaviorRanges() error = %v, want it to mention %q", err, test.want)
			}
		})
	}
}
