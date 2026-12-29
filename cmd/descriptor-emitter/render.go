package main

import (
	"bytes"
	"context"
	"fmt"
	"go/format"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/sdkshape"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// constraintPatterns projects a constraint table to wire -> pattern, the
// one column OmitZero derivation reads; the projection lets the SDK's root
// and settings tables share deriveOmitZero despite their distinct
// FieldConstraint struct types.
func constraintPatterns[C any](table map[string]C, pattern func(C) string) map[string]string {
	out := make(map[string]string, len(table))
	for wire, constraint := range table {
		out[wire] = pattern(constraint)
	}
	return out
}

const basetypesPackage = "github.com/hashicorp/terraform-plugin-framework/types/basetypes"

// modelMember is one field of the emitted model struct.
type modelMember struct {
	Name string
	Type string
	Tag  string
}

// modelTypeFor renders the model member type an attribute wants: the plain
// types.X for a framework value, the custom type itself (with its import)
// for anything else.
func modelTypeFor(ctx context.Context, t attr.Type, imports map[string]string) string {
	rt := reflect.TypeOf(t.ValueType(ctx))
	if rt.PkgPath() == basetypesPackage {
		return "types." + strings.TrimSuffix(rt.Name(), "Value")
	}
	alias := rt.PkgPath()[strings.LastIndex(rt.PkgPath(), "/")+1:]
	imports[rt.PkgPath()] = alias
	return alias + "." + rt.Name()
}

// deriveModel lists the model struct's members: id and site first where the
// schema serves them, then the mapping's managed attributes in artifact
// order, then whatever else the schema declares (sorted), then blocks
// (sorted), then timeouts on a managed resource.
func deriveModel(
	ctx context.Context, s surface, built schema.Schema, doc *mapping, imports map[string]string,
) []modelMember {
	var out []modelMember
	seen := map[string]bool{}
	add := func(name string) {
		if seen[name] {
			return
		}
		attribute, ok := built.Attributes[name]
		if !ok {
			return
		}
		seen[name] = true
		out = append(out, modelMember{
			Name: camel(name),
			Type: modelTypeFor(ctx, attribute.GetType(), imports),
			Tag:  name,
		})
	}
	add("id")
	add("site")
	for _, f := range doc.Fields {
		if f.Disposition == "managed" && f.TerraformName != "" {
			add(f.TerraformName)
		}
	}
	rest := make([]string, 0, len(built.Attributes))
	for name := range built.Attributes {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		add(name)
	}
	blocks := make([]string, 0, len(built.Blocks))
	for name := range built.Blocks {
		blocks = append(blocks, name)
	}
	sort.Strings(blocks)
	for _, name := range blocks {
		out = append(out, modelMember{
			Name: camel(name),
			Type: modelTypeFor(ctx, built.Blocks[name].Type(), imports),
			Tag:  name,
		})
	}
	if s.section == "" {
		imports["github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"] = "timeouts"
		out = append(out, modelMember{Name: "Timeouts", Type: "timeouts.Value", Tag: "timeouts"})
	}
	return out
}

func render(
	ctx context.Context, s surface, doc *mapping, sdk *sdkshape.Package, hand handFacts,
) ([]byte, error) {
	structName := doc.SDKStruct
	patterns := constraintPatterns(ui.FieldConstraints[structName],
		func(c ui.FieldConstraint) string { return c.Pattern })
	if s.section != "" {
		var err error
		if structName, err = sectionStruct(s.section, sdk); err != nil {
			return nil, err
		}
		patterns = constraintPatterns(settings.FieldConstraints["Setting"+structName],
			func(c settings.FieldConstraint) string { return c.Pattern })
	}
	sdkType, sdkLookup := "ui."+structName, structName
	if s.section != "" {
		sdkType, sdkLookup = "settings."+structName, "settings."+structName
	}
	members, ok := sdk.Members(sdkLookup)
	if !ok {
		return nil, fmt.Errorf("the SDK has no struct %s", sdkLookup)
	}
	built := s.built(ctx)
	fields, err := deriveFields(built, doc, members, patterns, hand)
	if err != nil {
		return nil, err
	}

	imports := map[string]string{
		"github.com/hashicorp/terraform-plugin-framework/types":                       "types",
		"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit": "resourcekit",
	}
	if s.section != "" {
		imports[goUnifiSettingsPackage] = "settings"
	} else {
		imports[goUnifiPackage] = "ui"
	}
	var model []modelMember
	if !s.handModel {
		model = deriveModel(ctx, s, built, doc, imports)
	}
	modelName := lowerCamelNaive(s.name) + "KitModel"
	if s.section != "" {
		modelName = lowerCamelNaive(s.name) + "Model"
	}

	var b bytes.Buffer
	if !s.handModel {
		fmt.Fprintf(&b, "type %s struct {\n", modelName)
		for _, m := range model {
			fmt.Fprintf(&b, "\t%s %s `tfsdk:%q`\n", m.Name, m.Type, m.Tag)
		}
		fmt.Fprintf(&b, "}\n\n")
	}

	if !s.handNested {
		renderNested(ctx, &b, s, built, doc, hand, imports)
	}

	fmt.Fprintf(&b, "// %s is every %s attribute whose mapping the pipeline's\n", lowerCamelNaive(s.name)+"GenFields", surfaceLabel(s))
	fmt.Fprintf(&b, "// artifacts fully determine. The hand descriptor lays its judgment fields\n")
	fmt.Fprintf(&b, "// over these with resourcekit.Override.\n")
	fmt.Fprintf(&b, "func %sGenFields() []resourcekit.Field[%s, %s] {\n", lowerCamelNaive(s.name), modelName, sdkType)
	fmt.Fprintf(&b, "\treturn []resourcekit.Field[%s, %s]{\n", modelName, sdkType)
	patchType := s.patchType
	if patchType == "" {
		patchType = sdkType + "Patch"
	}
	for _, f := range fields {
		if f.ReadOnly {
			fmt.Fprintf(&b, "\t\tresourcekit.ReadOnly[%s, %s](\n", modelName, sdkType)
		}
		slice := strings.HasPrefix(optType(f.Kind), "OptSlice")
		if patched := s.patch && !f.ReadOnly; patched && slice {
			fmt.Fprintf(&b, "\t\tresourcekit.PatchedSlice(\n")
		} else if patched {
			fmt.Fprintf(&b, "\t\tresourcekit.Patched(\n")
		}
		if f.Kind == "StringPtrField" {
			// A plain types.String over a *string is StringLikePtrField
			// instantiated at types.String, the shape the hand descriptors use.
			imports["github.com/hashicorp/terraform-plugin-framework/types/basetypes"] = "basetypes"
			fmt.Fprintf(&b, "\t\tresourcekit.StringLikePtrField[%s, %s, types.String]{\n", modelName, sdkType)
		} else {
			fmt.Fprintf(&b, "\t\tresourcekit.%s[%s, %s]{\n", f.Kind, modelName, sdkType)
		}
		fmt.Fprintf(&b, "\t\t\tWire:  %q,\n", f.Wire)
		fmt.Fprintf(&b, "\t\t\tModel: func(m *%s) %s { return &m.%s },\n", modelName, modelValueType[f.Kind], f.Model)
		fmt.Fprintf(&b, "\t\t\tSDK:   func(s *%s) %s { return &s.%s },\n", sdkType, sdkValueType[f.Kind], f.SDK)
		if f.Kind == "StringPtrField" {
			fmt.Fprintf(&b, "\t\t\tNew:   func(v basetypes.StringValue) types.String { return v },\n")
		}
		if f.Elide != "" {
			fmt.Fprintf(&b, "\t\t\tElide: resourcekit.%s,\n", f.Elide)
		}
		if f.OmitZero {
			fmt.Fprintf(&b, "\t\t\tOmitZero: true,\n")
		}
		if f.SuppressEmpty {
			fmt.Fprintf(&b,
				"\t\t\tWriteWhen: func(m *%s) bool { return !m.%s.IsNull() && m.%s.ValueString() != \"\" },\n",
				modelName, f.Model, f.Model)
		}
		if f.ConditionalOmit != nil {
			quoted := make([]string, len(f.ConditionalOmit.OmitValues))
			for i, v := range f.ConditionalOmit.OmitValues {
				quoted[i] = fmt.Sprintf("%q", v)
			}
			fmt.Fprintf(&b, "\t\t\tWriteWhen: func(m *%s) bool {\n", modelName)
			fmt.Fprintf(&b, "\t\t\t\tswitch m.%s.ValueString() {\n", f.ConditionalOmit.DiscriminatorModel)
			fmt.Fprintf(&b, "\t\t\t\tcase %s:\n", strings.Join(quoted, ", "))
			fmt.Fprintf(&b, "\t\t\t\t\treturn false\n")
			fmt.Fprintf(&b, "\t\t\t\tdefault:\n")
			fmt.Fprintf(&b, "\t\t\t\t\treturn true\n")
			fmt.Fprintf(&b, "\t\t\t\t}\n")
			fmt.Fprintf(&b, "\t\t\t},\n")
		}
		if f.ReadOnly {
			fmt.Fprintf(&b, "\t\t}),\n")
			continue
		}
		if s.patch {
			imports[goUnifiPackage] = "ui"
			fmt.Fprintf(&b, "\t\t}, func(p *%s) *ui.%s { return &p.%s }", patchType, optType(f.Kind), f.SDK)
			if s.replaces && (f.Clears || f.SuppressEmpty) {
				fmt.Fprintf(&b, ", resourcekit.ClearDelete")
			}
			if slices.Contains(s.clearZero, f.Wire) {
				fmt.Fprintf(&b, ", resourcekit.ClearZero")
			}
			fmt.Fprintf(&b, "),\n")
			continue
		}
		fmt.Fprintf(&b, "\t\t},\n")
	}
	fmt.Fprintf(&b, "\t}\n}\n")

	if err := renderBranch(&b, s, doc, members, sdkType); err != nil {
		return nil, err
	}

	if s.mirror {
		if err := renderMirrorSection(&b, s, modelName, sdkType, imports); err != nil {
			return nil, err
		}
	}
	if s.crud {
		if err := renderCRUD(&b, s, doc, sdk, modelName, sdkType, imports); err != nil {
			return nil, err
		}
	}
	if s.singleton {
		if err := renderSingleton(&b, s, doc, sdk, modelName, sdkType, imports); err != nil {
			return nil, err
		}
	}

	// The import block is rendered last, once the body has declared every
	// package it needs, then spliced ahead of the body.
	var file bytes.Buffer
	fmt.Fprintf(&file, "// Code generated by cmd/descriptor-emitter. DO NOT EDIT.\n\npackage unifi\n\n")
	renderImports(&file, imports)
	b.WriteTo(&file) //nolint:errcheck // bytes.Buffer writes cannot fail

	source, err := format.Source(file.Bytes())
	if err != nil {
		return nil, fmt.Errorf("formatting: %w\n%s", err, file.String())
	}
	return source, nil
}

func surfaceLabel(s surface) string {
	if s.section != "" {
		return "unifi_setting " + s.section
	}
	return "unifi_" + s.name
}

// renderImports writes the file's import block in the repo's gci grouping:
// standard library (none here), then everything else alphabetically.
func renderImports(b *bytes.Buffer, imports map[string]string) {
	paths := make([]string, 0, len(imports))
	for path := range imports {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	fmt.Fprintf(b, "import (\n")
	for _, path := range paths {
		alias := imports[path]
		if alias == path[strings.LastIndex(path, "/")+1:] {
			fmt.Fprintf(b, "\t%q\n", path)
			continue
		}
		fmt.Fprintf(b, "\t%s %q\n", alias, path)
	}
	fmt.Fprintf(b, ")\n\n")
}

// renderBranch emits, for a surface whose policy names a branch, the wires
// that select it and a function setting their values on a fresh SDK object,
// so the hand descriptor's New and AlwaysWire read the policy's one copy.
func renderBranch(b *bytes.Buffer, s surface, doc *mapping, members map[string]sdkshape.Member, sdkType string) error {
	if len(doc.Branch) == 0 {
		return nil
	}
	name := lowerCamelNaive(s.name)
	wires := branchWires(doc)
	quoted := make([]string, len(wires))
	for i, wire := range wires {
		quoted[i] = strconv.Quote(wire)
	}
	fmt.Fprintf(b, "\n// %sBranchWires names the discriminator wires every %s object\n", name, surfaceLabel(s))
	fmt.Fprintf(b, "// carries, from its policy's branch.\n")
	fmt.Fprintf(b, "var %sBranchWires = []string{%s}\n", name, strings.Join(quoted, ", "))
	fmt.Fprintf(b, "\n// %sBranch sets the discriminator values every %s object carries,\n", name, surfaceLabel(s))
	fmt.Fprintf(b, "// from its policy's branch.\n")
	fmt.Fprintf(b, "func %sBranch(s *%s) {\n", name, sdkType)
	for _, wire := range wires {
		member, ok := members[wire]
		if !ok {
			return fmt.Errorf("%s: branch names %q, which %s does not carry", s.name, wire, sdkType)
		}
		if !member.String {
			return fmt.Errorf("%s: branch wire %q is not a string field of %s", s.name, wire, sdkType)
		}
		value := strconv.Quote(doc.Branch[wire])
		if member.Pointer {
			fmt.Fprintf(b, "\ts.%s = new(%s)\n", member.GoName, value)
			continue
		}
		fmt.Fprintf(b, "\ts.%s = %s\n", member.GoName, value)
	}
	fmt.Fprintf(b, "}\n")
	return nil
}

// branchWires is the policy branch's wires, sorted.
func branchWires(doc *mapping) []string {
	wires := make([]string, 0, len(doc.Branch))
	for wire := range doc.Branch {
		wires = append(wires, wire)
	}
	sort.Strings(wires)
	return wires
}

// generatedLists names the string-list variables renderBranch writes for s.
func generatedLists(s surface, doc *mapping) map[string][]string {
	if len(doc.Branch) == 0 {
		return nil
	}
	return map[string][]string{lowerCamelNaive(s.name) + "BranchWires": branchWires(doc)}
}
