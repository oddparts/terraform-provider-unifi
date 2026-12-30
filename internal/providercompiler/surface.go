package providercompiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"slices"
	"strings"

	"oddparts.dev/terraform-provider-unifi/internal/cmdio"
)

// controllerPolicy states how a managed resource sits on the controller, the
// facts only the provider's hand-written Go otherwise holds.
type controllerPolicy struct {
	Endpoint string              `json:"endpoint"`
	Match    map[string][]string `json:"match,omitempty"`
	ImportID string              `json:"import_id,omitempty"`
	// Aliases are further type names served with the same schema.
	Aliases []string `json:"aliases,omitempty"`
	// Sources places a companion struct's fields, keyed by struct name.
	Sources map[string]sourceRecord `json:"sources,omitempty"`
	// WriteOnly lists the write-only attributes grafted onto the schema.
	WriteOnly []writeOnlyPolicy `json:"write_only,omitempty"`
}

type sourceRecord struct {
	Section  string `json:"section,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	// Prefix is the JSON path of the struct within its record.
	Prefix string `json:"prefix,omitempty"`
}

type writeOnlyPolicy struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	For     string `json:"for"`
}

// SurfaceResource is one resource of the generated surface package.
type SurfaceResource struct {
	Type, Endpoint, ImportID string
	Match                    map[string][]string
	Attributes               []SurfaceAttribute
}

// SurfaceAttribute mirrors surface.Attribute.
type SurfaceAttribute struct {
	Path                       string
	Wire                       []string
	Section, Endpoint          string
	ProviderOnly               bool
	WriteOnlyFor, ComplementOf string
	ElementKey                 string
}

type surfaceMapper struct {
	sources map[string]sourceRecord
	// facts holds what policy says about a path. A path with none takes its
	// ancestor's: a claim or a provider-owned object covers its members.
	facts map[string]SurfaceAttribute
}

func (m *surfaceMapper) set(path, source, section string, wires ...string) {
	record := m.sources[source]
	fact := m.facts[path]
	fact.Path = path
	fact.Section, fact.Endpoint = record.Section, record.Endpoint
	if fact.Section == "" {
		fact.Section = section
	}
	for _, wire := range wires {
		if record.Prefix != "" {
			wire = record.Prefix + "." + wire
		}
		fact.Wire = append(fact.Wire, wire)
	}
	m.facts[path] = fact
}

func (m *surfaceMapper) fields(prefix, wirePrefix, section string, fields []fieldPolicy) {
	for _, field := range fields {
		if field.Disposition == "omitted" || field.TerraformName == "" {
			continue
		}
		path := prefix + field.TerraformName
		wire := wirePrefix + field.StructuralName
		switch {
		case field.StructuralName != "":
			m.set(path, field.StructuralSource, section, wire)
		case len(field.Wire) > 0:
			m.set(path, field.StructuralSource, section, field.Wire...)
		default:
			m.facts[path] = SurfaceAttribute{Path: path, ProviderOnly: true}
		}
		if field.ComplementOf != "" {
			m.facts[path] = SurfaceAttribute{Path: path, ComplementOf: prefix + field.ComplementOf}
			m.set(path, field.StructuralSource, section, wirePrefix+field.ComplementOf)
		}
		if field.ElementKey != "" {
			fact := m.facts[path]
			fact.ElementKey = field.ElementKey
			m.facts[path] = fact
		}
		m.fields(path+".", wire+".", section, field.Fields)
	}
}

// surfaceResources maps every attribute of a compiled schema onto the
// controller.
func surfaceResources(rules policy, schema codeSchema) ([]SurfaceResource, error) {
	controller := rules.Controller
	mapper := &surfaceMapper{sources: controller.Sources, facts: map[string]SurfaceAttribute{}}
	mapper.fields("", "", "", rules.Fields)
	for _, grouping := range rules.Groupings {
		section := ""
		if controller.Endpoint == "get/setting" {
			section = grouping.TerraformName
		}
		// The grouping itself sits in its first member's record.
		if len(grouping.Members) > 0 {
			if record := controller.Sources[grouping.Members[0].StructuralSource]; record.Section != "" {
				section = record.Section
			}
		}
		mapper.facts[grouping.TerraformName] = SurfaceAttribute{Path: grouping.TerraformName, Section: section, Wire: grouping.Wire}
		for _, member := range grouping.Members {
			path := grouping.TerraformName + "." + member.TerraformName
			wire := member.StructuralName
			if member.ElementMember != "" {
				wire += "." + member.ElementMember
			}
			switch {
			case wire != "":
				mapper.set(path, member.StructuralSource, section, wire)
			case len(member.Wire) > 0:
				mapper.set(path, member.StructuralSource, section, member.Wire...)
			default:
				mapper.facts[path] = SurfaceAttribute{Path: path, ProviderOnly: true}
			}
			mapper.fields(path+".", wire+".", mapper.facts[path].Section, member.Fields)
		}
	}
	for _, flattening := range rules.Flattenings {
		for _, member := range flattening.Members {
			if member.Disposition != "omitted" {
				mapper.set(member.TerraformName, flattening.StructuralSource, "",
					flattening.StructuralName+"."+member.StructuralName)
			}
		}
	}
	for _, claim := range rules.Claims {
		for _, path := range claim.TerraformMembers {
			section := mapper.facts[path].Section
			delete(mapper.facts, path)
			for _, name := range claim.StructuralNames {
				source, name := unqualifyField(name)
				if source == "" {
					source = claim.StructuralSource
				}
				mapper.set(path, source, section, name)
			}
		}
	}
	for _, owned := range rules.ProviderOwned {
		fact := SurfaceAttribute{
			Path: owned.TerraformName, Wire: owned.Wire,
			ProviderOnly: len(owned.Wire) == 0, ComplementOf: owned.ComplementOf,
		}
		mapper.facts[fact.Path] = fact
	}

	attributes := map[string]SurfaceAttribute{}
	var walk func(prefix string, inherited *SurfaceAttribute, members []codeAttribute) error
	walk = func(prefix string, inherited *SurfaceAttribute, members []codeAttribute) error {
		for _, member := range members {
			path := prefix + member.Name
			fact, stated := mapper.facts[path]
			if !stated {
				if inherited == nil {
					return fmt.Errorf("surface: no controller field is stated for %q", path)
				}
				fact = *inherited
				fact.Path, fact.ElementKey = path, ""
			}
			attributes[path] = fact
			var body emitBody
			if err := json.Unmarshal(member.Definition, &body); err != nil {
				return fmt.Errorf("surface: %s: %w", path, err)
			}
			nested := body.Attributes
			if body.NestedObject != nil {
				nested = body.NestedObject.Attributes
			}
			var down *SurfaceAttribute
			if len(fact.Wire) > 0 || fact.ProviderOnly {
				down = &fact
			}
			if err := walk(path+".", down, nested); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk("", nil, slices.Concat(schema.Attributes, schema.Blocks)); err != nil {
		return nil, err
	}
	// Grafted onto the served schema by hand, so absent from the compiled one.
	for _, owned := range rules.ProviderOwned {
		if len(owned.Attribute) == 0 {
			attributes[owned.TerraformName] = mapper.facts[owned.TerraformName]
		}
	}
	for _, pair := range controller.WriteOnly {
		plain, ok := attributes[pair.For]
		if !ok {
			return nil, fmt.Errorf("surface: write_only %q is for %q, which is not an attribute", pair.Path, pair.For)
		}
		plain.Path, plain.WriteOnlyFor = pair.Path, pair.For
		attributes[pair.Path] = plain
		attributes[pair.Version] = SurfaceAttribute{Path: pair.Version, ProviderOnly: true}
	}

	resource := SurfaceResource{
		Type: rules.Resource, Endpoint: controller.Endpoint, ImportID: controller.ImportID,
		Match: controller.Match,
	}
	if resource.ImportID == "" {
		resource.ImportID = "{id}"
	}
	if resource.Match == nil && len(rules.Branch) > 0 {
		resource.Match = map[string][]string{}
		for key, value := range rules.Branch {
			resource.Match[key] = []string{value}
		}
	}
	for _, path := range cmdio.SortedKeys(attributes) {
		resource.Attributes = append(resource.Attributes, attributes[path])
	}
	resources := []SurfaceResource{resource}
	for _, alias := range controller.Aliases {
		resource.Type = alias
		resources = append(resources, resource)
	}
	return resources, nil
}

// EmitSurface renders the generated half of the surface package.
func EmitSurface(resources []SurfaceResource) ([]byte, error) {
	slices.SortFunc(resources, func(a, b SurfaceResource) int { return strings.Compare(a.Type, b.Type) })
	var out bytes.Buffer
	out.WriteString("// Code generated by cmd/provider-spec-compiler. DO NOT EDIT.\n\npackage surface\n\n" +
		"// Resources lists every managed resource, sorted by Type.\nvar Resources = []Resource{\n")
	for _, resource := range resources {
		fmt.Fprintf(&out, "{\nType: %q,\nEndpoint: %q,\nImportID: %q,\n", resource.Type, resource.Endpoint, resource.ImportID)
		if len(resource.Match) > 0 {
			out.WriteString("Match: map[string][]string{")
			for _, key := range cmdio.SortedKeys(resource.Match) {
				fmt.Fprintf(&out, "%q: %s,", key, stringElements(resource.Match[key]))
			}
			out.WriteString("},\n")
		}
		out.WriteString("Attributes: []Attribute{\n")
		for _, a := range resource.Attributes {
			fmt.Fprintf(&out, "{Path: %q", a.Path)
			if len(a.Wire) > 0 {
				fmt.Fprintf(&out, ", Wire: []string%s", stringElements(a.Wire))
			}
			for _, text := range []struct{ name, value string }{
				{"Section", a.Section},
				{"Endpoint", a.Endpoint},
				{"WriteOnlyFor", a.WriteOnlyFor},
				{"ComplementOf", a.ComplementOf},
				{"ElementKey", a.ElementKey},
			} {
				if text.value != "" {
					fmt.Fprintf(&out, ", %s: %q", text.name, text.value)
				}
			}
			if a.ProviderOnly {
				out.WriteString(", ProviderOnly: true")
			}
			out.WriteString("},\n")
		}
		out.WriteString("},\n},\n")
	}
	out.WriteString("}\n")
	return format.Source(out.Bytes())
}

func stringElements(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return "{" + strings.Join(quoted, ", ") + "}"
}
