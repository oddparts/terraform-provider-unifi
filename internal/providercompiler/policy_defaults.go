package providercompiler

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"slices"
	"strings"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/cmdio"
	"oddparts.dev/go-unifi/meta"
)

// applyPolicyDefaults fills in what a policy leaves out because it is always
// the same or follows from the rest, so everything after it reads one full form.
func applyPolicyDefaults(rules *policy, source projection) error {
	if rules.GeneratorName == "" {
		rules.GeneratorName = strings.TrimPrefix(rules.Resource, "unifi_")
		if rules.SurfaceKind == DataSource {
			rules.GeneratorName += "_ds"
		}
	}
	addStandardAttributes(rules)

	owners := omissionOwners(source)
	defaults := fieldDefaults{kind: rules.SurfaceKind}
	if err := defaults.fields(rules.Fields, func(field fieldPolicy) []meta.FieldMeta {
		return owners[field.StructuralSource].Fields
	}); err != nil {
		return err
	}
	for g := range rules.Groupings {
		grouping := &rules.Groupings[g]
		var err error
		if grouping.Attribute, err = expandExpressions(grouping.Attribute); err != nil {
			return fmt.Errorf("grouping %q: %w", grouping.TerraformName, err)
		}
		for m := range grouping.Members {
			member := &grouping.Members[m]
			if member.StructuralSource == "" {
				member.StructuralSource = grouping.StructuralSource
			}
			// The two types share the members a default touches.
			field := []fieldPolicy{{
				StructuralName: member.StructuralName, TerraformName: member.TerraformName,
				TerraformType: member.TerraformType, Disposition: member.Disposition,
				Attribute: member.Attribute, Fields: member.Fields, Settability: member.Settability,
			}}
			if err := defaults.fields(field, func(fieldPolicy) []meta.FieldMeta {
				return owners[member.StructuralSource].Fields
			}); err != nil {
				return fmt.Errorf("grouping %q: %w", grouping.TerraformName, err)
			}
			member.TerraformName, member.Disposition = field[0].TerraformName, field[0].Disposition
			member.Attribute, member.Settability = field[0].Attribute, field[0].Settability
		}
	}
	for f := range rules.Flattenings {
		for m := range rules.Flattenings[f].Members {
			member := &rules.Flattenings[f].Members[m]
			defaultNames(member.StructuralName, &member.TerraformName, &member.Disposition)
			var err error
			if member.Attribute, err = expandExpressions(member.Attribute); err != nil {
				return fmt.Errorf("flattening %q: %w", member.TerraformName, err)
			}
		}
	}
	for p := range rules.ProviderOwned {
		owned := &rules.ProviderOwned[p]
		defaultNames("", &owned.TerraformName, &owned.Disposition)
		var err error
		if owned.Attribute, err = expandExpressions(owned.Attribute); err != nil {
			return fmt.Errorf("provider-owned %q: %w", owned.TerraformName, err)
		}
	}
	return nil
}

// addStandardAttributes adds the id, site and timeouts attributes as nearly
// every surface has them. A surface that differs declares its own.
func addStandardAttributes(rules *policy) {
	attribute := func(disposition, description string, modifiers ...string) json.RawMessage {
		body := map[string]any{"computed_optional_required": disposition, "description": description}
		if rules.SurfaceKind == ManagedResource {
			body["plan_modifiers"] = modifiers
		}
		encoded, _ := json.Marshal(body) // strings only
		return encoded
	}
	const keep = "stringplanmodifier.UseNonNullStateForUnknown()"
	if rules.IDDescription != "" {
		rules.Fields = append(rules.Fields, fieldPolicy{
			StructuralName: "_id", TerraformName: "id",
			Attribute: attribute("computed", rules.IDDescription, keep),
		})
	}
	if rules.SiteDescription != "" {
		rules.ProviderOwned = append(rules.ProviderOwned, providerOwnedPolicy{
			TerraformName: "site", TerraformType: "string",
			Attribute: attribute("computed_optional", rules.SiteDescription,
				"stringplanmodifier.RequiresReplace()", keep),
		})
	}
	if !slices.ContainsFunc(rules.ProviderOwned, func(owned providerOwnedPolicy) bool {
		return owned.TerraformName == "timeouts"
	}) {
		rules.ProviderOwned = append(rules.ProviderOwned, providerOwnedPolicy{TerraformName: "timeouts"})
	}
}

func defaultNames(structuralName string, terraformName, disposition *string) {
	if *terraformName == "" {
		*terraformName = structuralName
	}
	if *disposition == "" {
		*disposition = "managed"
	}
}

type fieldDefaults struct{ kind SurfaceKind }

func (d fieldDefaults) fields(fields []fieldPolicy, siblings func(fieldPolicy) []meta.FieldMeta) error {
	for i := range fields {
		field := &fields[i]
		defaultNames(field.StructuralName, &field.TerraformName, &field.Disposition)
		if field.Disposition == "omitted" {
			continue
		}
		structural, observed := structuralMemberField(siblings(*field), field.StructuralName)
		attribute, err := expandExpressions(field.Attribute)
		if err != nil {
			return fmt.Errorf("field %q: %w", field.TerraformName, err)
		}
		body := map[string]json.RawMessage{}
		if len(attribute) > 0 {
			if err := json.Unmarshal(attribute, &body); err != nil {
				return fmt.Errorf("field %q attribute: %w", field.TerraformName, err)
			}
		}
		element, collection := structuralElementType(structural.Type)
		if _, declared := body["element_type"]; observed && collection && !declared {
			body["element_type"] = json.RawMessage(fmt.Sprintf(`{%q: {}}`, element))
		}
		if _, declared := body["computed_optional_required"]; !declared && blockNesting(field.TerraformType) == "" {
			switch {
			case d.kind == DataSource:
				body["computed_optional_required"] = json.RawMessage(`"computed"`)
			case d.kind == ManagedResource && observed && field.Settability == "":
				field.Settability = settabilityDerived
			}
		}
		if field.Attribute, err = json.Marshal(body); err != nil {
			return err
		}
		if err := d.fields(field.Fields, func(fieldPolicy) []meta.FieldMeta { return structural.Fields }); err != nil {
			return err
		}
	}
	return nil
}

// omitUnlisted omits the fields no policy entry names and none needs to: the
// envelope, a field no served release stores, and every field of an action,
// which writes none.
func omitUnlisted(rules *policy, source projection, releases []behaviorRelease) error {
	claimed, _, err := claimedStructuralFields(rules.SurfaceKind, rules.Claims)
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for name := range claimed {
		named[name] = true
	}
	for _, field := range rules.Fields {
		named[qualifyField(field.StructuralSource, field.StructuralName)] = true
	}
	for _, grouping := range rules.Groupings {
		for _, member := range grouping.Members {
			named[qualifyField(member.StructuralSource, member.StructuralName)] = true
		}
	}
	for _, flattening := range rules.Flattenings {
		named[qualifyField(flattening.StructuralSource, flattening.StructuralName)] = true
	}
	owners := omissionOwners(source)
	for _, qualifier := range cmdio.SortedKeys(owners) {
		for _, field := range owners[qualifier].Fields {
			if named[qualifyField(qualifier, field.Wire)] {
				continue
			}
			row := deriveOmissionReason(owners[qualifier], field.Wire, releases)
			switch row.Reason {
			case reasonEnvelope:
			case reasonDiscarded, reasonStoredOnNoBranch, reasonRefusedOnEveryBranch:
				if len(row.Releases) > 0 {
					continue
				}
			default:
				if rules.SurfaceKind != Action {
					continue
				}
			}
			rules.Fields = append(rules.Fields, fieldPolicy{
				StructuralSource: qualifier, StructuralName: field.Wire,
				TerraformName: field.Wire, Disposition: "omitted",
			})
		}
	}
	return nil
}

// expandExpressions writes out the short forms of an attribute body: a Go
// expression in plan_modifiers, validators or a custom default stands for
// itself with its imports, a custom type for its value type's name, and any
// other default for a static one.
func expandExpressions(attribute json.RawMessage) (json.RawMessage, error) {
	if len(attribute) == 0 {
		return attribute, nil
	}
	var body any
	if err := json.Unmarshal(attribute, &body); err != nil {
		return nil, fmt.Errorf("attribute: %w", err)
	}
	if err := expandIn(body); err != nil {
		return nil, err
	}
	return json.Marshal(body)
}

func expandIn(value any) error {
	switch value := value.(type) {
	case []any:
		for _, element := range value {
			if err := expandIn(element); err != nil {
				return err
			}
		}
	case map[string]any:
		for key, member := range value {
			var err error
			switch key {
			case "plan_modifiers", "validators":
				entries, _ := member.([]any)
				for i, entry := range entries {
					if text, short := entry.(string); short {
						if entries[i], err = customExpression(text); err != nil {
							return err
						}
					}
				}
			case "custom_type":
				if name, short := member.(string); short {
					imports, err := expressionImports(name)
					if err != nil {
						return err
					}
					value[key] = map[string]any{"import": imports[0], "type": name + "Type{}", "value_type": name}
				}
			case "default":
				body, long := member.(map[string]any)
				if !long {
					value[key] = map[string]any{"static": member}
				} else if text, short := body["custom"].(string); short {
					if value[key], err = customExpression(text); err != nil {
						return err
					}
				}
			}
			if err := expandIn(value[key]); err != nil {
				return err
			}
		}
	}
	return nil
}

func customExpression(text string) (map[string]any, error) {
	imports, err := expressionImports(text)
	if err != nil {
		return nil, err
	}
	return map[string]any{"custom": map[string]any{"imports": imports, "schema_definition": text}}, nil
}

// expressionImports finds the packages a Go expression names.
func expressionImports(text string) ([]any, error) {
	expression, err := parser.ParseExpr(text)
	if err != nil {
		return nil, fmt.Errorf("%q is not a Go expression: %w", text, err)
	}
	paths := map[string]string{}
	ast.Inspect(expression, func(node ast.Node) bool {
		if selector, ok := node.(*ast.SelectorExpr); ok {
			if name, ok := selector.X.(*ast.Ident); ok {
				paths[name.Name] = expressionPackage(name.Name)
			}
		}
		return true
	})
	if len(paths) == 0 {
		return nil, fmt.Errorf("%q names no package", text)
	}
	imports := make([]any, 0, len(paths))
	for _, name := range cmdio.SortedKeys(paths) {
		if paths[name] == "" {
			return nil, fmt.Errorf("%q uses package %q, whose import path is not known", text, name)
		}
		imports = append(imports, map[string]any{"path": paths[name]})
	}
	return imports, nil
}

func expressionPackage(name string) string {
	switch name {
	case "regexp", "time":
		return name
	case "path", "types":
		return frameworkPath + name
	case "timetypes":
		return "github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	case "cidrtypes", "hwtypes", "iptypes":
		return "github.com/hashicorp/terraform-plugin-framework-nettypes/" + name
	case "planmodifiers", "validators":
		return "github.com/ubiquiti-community/terraform-provider-unifi/unifi/" + name
	}
	if strings.HasSuffix(name, "planmodifier") {
		return frameworkPath + "resource/schema/" + name
	}
	if strings.HasSuffix(name, "validator") {
		return "github.com/hashicorp/terraform-plugin-framework-validators/" + name
	}
	return ""
}
