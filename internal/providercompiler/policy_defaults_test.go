package providercompiler

import (
	"bytes"
	"strings"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

// defaultsFixture is a surface over one struct with an envelope field, one no
// release stores, and one nothing is known of.
func defaultsFixture(t *testing.T, kind SurfaceKind, policy map[string]any) fixture {
	t.Helper()
	sdk, err := newSDK(nil, []meta.ResourceMeta{{
		Package: "unifi", GoType: "Widget", Name: "Widget",
		Fields: []meta.FieldMeta{
			{Wire: "_id", GoName: "ID", Type: "string", Envelope: true},
			{Wire: "site_id", GoName: "SiteID", Type: "string", Envelope: true},
			{Wire: "name", GoName: "Name", Type: "string"},
			{Wire: "tags", GoName: "Tags", Type: "array<string>"},
			{Wire: "ttl", GoName: "TTL", Type: "int64"},
			{Wire: "gone", GoName: "Gone", Type: "string"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	policy["format_version"], policy["surface_kind"], policy["resource"] = 1, kind, "unifi_widget"
	policy["sdk_structs"] = []string{"Widget"}
	return fixture{SDK: sdk, Policy: mustJSON(t, policy), Behavior: testBehaviorReleases(t, map[string]any{
		"controller_version": "10.6.101", "discarded": map[string]any{"Widget": []string{"gone"}},
	})}
}

func customEntry(expression string, paths ...string) map[string]any {
	var imports []map[string]string
	for _, path := range paths {
		imports = append(imports, map[string]string{"path": path})
	}
	return map[string]any{"custom": map[string]any{"imports": imports, "schema_definition": expression}}
}

func TestShortPolicyCompilesLikeTheFullOne(t *testing.T) {
	const modifiers = "github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	keep := customEntry("stringplanmodifier.UseNonNullStateForUnknown()", modifiers)
	replace := customEntry("stringplanmodifier.RequiresReplace()", modifiers)
	full := map[string]any{
		"generator_name": "widget", "description": "A widget.",
		"fields": []map[string]any{
			{"structural_name": "_id", "terraform_name": "id", "disposition": "managed", "attribute": map[string]any{
				"computed_optional_required": "computed", "description": "The ID.", "plan_modifiers": []any{keep},
			}},
			{
				"structural_name": "name", "terraform_name": "name", "disposition": "managed", "settability": "derived",
				"attribute": map[string]any{"description": "The name."},
			},
			{
				"structural_name": "tags", "terraform_name": "tags", "terraform_type": "list", "disposition": "managed",
				"attribute": map[string]any{
					"computed_optional_required": "optional", "description": "The tags.", "element_type": map[string]any{"string": map[string]any{}},
				},
			},
			{
				"structural_name": "ttl", "terraform_name": "ttl", "terraform_type": "string", "disposition": "managed",
				"attribute": map[string]any{
					"computed_optional_required": "optional", "description": "The TTL.",
					"custom_type": map[string]any{
						"import": map[string]string{"path": "github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"},
						"type":   "timetypes.GoDurationType{}", "value_type": "timetypes.GoDuration",
					},
					"validators": []any{customEntry("validators.GoDurationMultipleOf(time.Second)",
						"github.com/ubiquiti-community/terraform-provider-unifi/unifi/validators", "time")},
				},
			},
		},
		"omitted": []string{"site_id", "gone"},
		"provider_owned": []map[string]any{
			{"terraform_name": "site", "terraform_type": "string", "disposition": "managed", "attribute": map[string]any{
				"computed_optional_required": "computed_optional", "description": "The site.",
				"plan_modifiers": []any{replace, keep},
			}},
			{"terraform_name": "timeouts", "disposition": "managed"},
		},
	}
	short := map[string]any{
		"description": "A widget.", "id_description": "The ID.", "site_description": "The site.",
		"fields": []map[string]any{
			{"structural_name": "name", "attribute": map[string]any{"description": "The name."}},
			{"structural_name": "tags", "terraform_type": "list", "attribute": map[string]any{
				"computed_optional_required": "optional", "description": "The tags.",
			}},
			{"structural_name": "ttl", "terraform_type": "string", "attribute": map[string]any{
				"computed_optional_required": "optional", "description": "The TTL.",
				"custom_type": "timetypes.GoDuration",
				"validators":  []string{"validators.GoDurationMultipleOf(time.Second)"},
			}},
		},
	}
	want, err := compileFixture(t, defaultsFixture(t, ManagedResource, full))
	if err != nil {
		t.Fatal(err)
	}
	got, err := compileFixture(t, defaultsFixture(t, ManagedResource, short))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Schema, want.Schema) {
		t.Errorf("schema:\n%s\nwant:\n%s", got.Schema, want.Schema)
	}
	if !bytes.Equal(got.MappingReport, want.MappingReport) {
		t.Errorf("mapping report:\n%s\nwant:\n%s", got.MappingReport, want.MappingReport)
	}
}

func TestPolicyDefaultsRefuseWhatNothingDecides(t *testing.T) {
	name := map[string]any{"structural_name": "name", "attribute": map[string]any{"description": "The name."}}
	for _, test := range []struct {
		name   string
		policy map[string]any
		want   string
	}{
		{
			"a field nothing explains",
			map[string]any{"fields": []any{name}, "omitted": []string{"tags"}},
			`unclassified structural field "ttl"`,
		},
		{"an expression from an unknown package", map[string]any{"fields": []any{map[string]any{
			"structural_name": "name", "attribute": map[string]any{"validators": []string{"mystery.Check()"}},
		}}}, `"mystery", whose import path is not known`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := compileFixture(t, defaultsFixture(t, ManagedResource, test.policy))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}
