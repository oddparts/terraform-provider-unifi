package providercompiler

import (
	"encoding/json"
	"strings"
	"testing"
)

func emitAttribute(kind SurfaceKind, attributeType, definition string) (string, error) {
	_, _, source, err := emitSchema(kind, "probe", codeSchema{Attributes: []codeAttribute{
		{Name: "value", Type: attributeType, Definition: json.RawMessage(definition)},
	}})
	return string(source), err
}

func TestEmitSchemaWriteOnly(t *testing.T) {
	source, err := emitAttribute(ManagedResource, "string",
		`{"computed_optional_required": "optional", "sensitive": true, "write_only": true}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package resource_probe", "func ProbeResourceSchema(", "WriteOnly: true,"} {
		if !strings.Contains(source, want) {
			t.Errorf("source lacks %q:\n%s", want, source)
		}
	}
}

// A key the emitter does not render must stop the compile, or the policy fact
// behind it disappears from the schema without a trace.
func TestEmitSchemaRefusesWhatItCannotRender(t *testing.T) {
	cases := map[string]struct {
		kind       SurfaceKind
		definition string
	}{
		"unknown key":      {ManagedResource, `{"computed_optional_required": "optional", "associated_external_type": {}}`},
		"unknown setting":  {ManagedResource, `{"computed_optional_required": "sometimes"}`},
		"data source plan": {DataSource, `{"computed_optional_required": "computed", "plan_modifiers": [{}]}`},
		"empty validator":  {ManagedResource, `{"computed_optional_required": "optional", "validators": [{}]}`},
		"default mismatch": {ManagedResource, `{"computed_optional_required": "computed_optional", "default": {"static": "on"}}`},
	}
	for name, test := range cases {
		attributeType := "string"
		if name == "default mismatch" {
			attributeType = "bool"
		}
		if source, err := emitAttribute(test.kind, attributeType, test.definition); err == nil {
			t.Errorf("%s: emitted without error:\n%s", name, source)
		}
	}
}
