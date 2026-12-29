package providercompiler

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

const createDefaultImport = "oddparts.dev/terraform-provider-unifi/unifi/createdefault"

// deriveCreateOnlyDefaults turns every schema default on an optional+computed
// attribute backed by a controller field into a create-only plan modifier.
//
// A schema Default applies whenever the configuration leaves the attribute
// out, so importing an object whose stored value differs from the default
// planned an update that rewrote it. Dropping the default instead is no
// better: the kit leaves an unknown attribute at the SDK struct's zero, and
// a field without omitempty then sends that zero on create. A create-only
// default keeps today's create exactly and keeps the read value everywhere
// else. Provider-owned attributes are not passed here; they hold no
// controller value to clobber, so their defaults stand.
func deriveCreateOnlyDefaults(surface string, attributes []codeAttribute) ([]codeAttribute, error) {
	out := make([]codeAttribute, 0, len(attributes))
	for _, attribute := range attributes {
		if len(attribute.Definition) == 0 {
			out = append(out, attribute)
			continue
		}
		var definition map[string]any
		if err := json.Unmarshal(attribute.Definition, &definition); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", surface, attribute.Name, err)
		}
		if err := createOnlyDefault(surface+"."+attribute.Name, attribute.Type, definition); err != nil {
			return nil, err
		}
		rewritten, err := json.Marshal(definition)
		if err != nil {
			return nil, err
		}
		attribute.Definition = rewritten
		out = append(out, attribute)
	}
	return out, nil
}

// planModifierFamily is the framework package prefix for each attribute type
// a default can sit on.
var planModifierFamily = map[string]string{
	"bool": "bool", "string": "string", "int64": "int64",
	"single_nested": "object", "set": "set", "list": "list",
}

// customDefaultForms maps a framework static-value default, by attribute
// type, to its package and the create-only constructor that replaces it.
var customDefaultForms = map[string]struct{ pkg, constructor string }{
	"single_nested": {"objectdefault", "createdefault.Object("},
	"set":           {"setdefault", "createdefault.Set("},
	"list":          {"listdefault", "createdefault.List("},
}

func createOnlyDefault(name, attributeType string, definition map[string]any) error {
	if err := nestedCreateOnlyDefaults(name, definition); err != nil {
		return err
	}
	raw, hasDefault := definition["default"]
	if !hasDefault || definition["computed_optional_required"] != "computed_optional" {
		return nil
	}
	family, ok := planModifierFamily[attributeType]
	if !ok {
		return fmt.Errorf("%s: a default on a %s attribute has no create-only form", name, attributeType)
	}
	defaults, _ := raw.(map[string]any)
	imports := []any{map[string]any{"path": createDefaultImport}}
	var expression string
	switch {
	case defaults["static"] != nil:
		value := defaults["static"]
		switch attributeType {
		case "bool":
			expression = fmt.Sprintf("createdefault.Bool(%t)", value)
		case "string":
			expression = fmt.Sprintf("createdefault.String(%q)", value)
		case "int64":
			number, isNumber := value.(float64)
			if !isNumber || number != math.Trunc(number) {
				return fmt.Errorf("%s: int64 default %v is not an integer", name, value)
			}
			expression = fmt.Sprintf("createdefault.Int64(%d)", int64(number))
		default:
			return fmt.Errorf("%s: a static default on a %s attribute has no create-only form", name, attributeType)
		}
	case defaults["custom"] != nil:
		custom, _ := defaults["custom"].(map[string]any)
		definitionText, _ := custom["schema_definition"].(string)
		form, known := customDefaultForms[attributeType]
		staticValue := form.pkg + ".StaticValue("
		if !known || !strings.HasPrefix(definitionText, staticValue) {
			return fmt.Errorf("%s: custom default %q has no create-only form", name, definitionText)
		}
		expression = form.constructor + strings.TrimPrefix(definitionText, staticValue)
		existing, _ := custom["imports"].([]any)
		for _, entry := range existing {
			if path, _ := entry.(map[string]any)["path"].(string); strings.HasSuffix(path, "/"+form.pkg) {
				continue
			}
			imports = append(imports, entry)
		}
	default:
		return fmt.Errorf("%s: default %v has no create-only form", name, raw)
	}
	delete(definition, "default")
	modifiers, _ := definition["plan_modifiers"].([]any)
	kept := []any{}
	subsumed := map[string]bool{
		family + "planmodifier.UseStateForUnknown()":        true,
		family + "planmodifier.UseNonNullStateForUnknown()": true,
	}
	for _, modifier := range modifiers {
		custom, _ := modifier.(map[string]any)["custom"].(map[string]any)
		if text, _ := custom["schema_definition"].(string); subsumed[text] {
			continue // subsumed: the create-only default keeps a non-null state the same way
		}
		kept = append(kept, modifier)
	}
	definition["plan_modifiers"] = append(kept, map[string]any{
		"custom": map[string]any{"imports": imports, "schema_definition": expression},
	})
	return nil
}

// nestedCreateOnlyDefaults descends into a nested attribute's or block's own
// attributes, wherever the specification keeps them.
func nestedCreateOnlyDefaults(name string, definition map[string]any) error {
	for _, holder := range []map[string]any{definition, mapAt(definition, "nested_object")} {
		if holder == nil {
			continue
		}
		members, _ := holder["attributes"].([]any)
		for _, member := range members {
			entry, _ := member.(map[string]any)
			memberName, _ := entry["name"].(string)
			for memberType, value := range entry {
				if memberType == "name" {
					continue
				}
				inner, ok := value.(map[string]any)
				if !ok {
					continue
				}
				if err := createOnlyDefault(name+"."+memberName, memberType, inner); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func mapAt(definition map[string]any, key string) map[string]any {
	value, _ := definition[key].(map[string]any)
	return value
}
