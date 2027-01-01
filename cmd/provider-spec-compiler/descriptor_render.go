package main

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"go/format"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"oddparts.dev/go-unifi/meta"
	"oddparts.dev/terraform-provider-unifi/internal/cmdio"
)

const (
	basetypesPackage       = "github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	goUnifiPackage         = "oddparts.dev/go-unifi/unifi"
	goUnifiSettingsPackage = goUnifiPackage + "/settings"
)

func emitDescriptors(ctx context.Context, descriptors string, mappings map[string][]byte) error {
	settingMapping := mappings["setting.mapping.json"]
	for _, s := range surfaces {
		if err := emitDescriptor(ctx, s, mappings[s.name+".mapping.json"], settingMapping, descriptors); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return nil
}

func emitDescriptor(
	ctx context.Context, s surface, mappingBytes, settingMapping []byte, descriptors string,
) error {
	if len(mappingBytes) == 0 {
		return fmt.Errorf("missing mapping report for %s", s.name)
	}
	doc, err := decodeMapping(s.name, mappingBytes)
	if err != nil {
		return err
	}
	hand, err := scanHandDescriptor(filepath.Join(descriptors, s.name+"_descriptor.go"))
	if err != nil {
		return err
	}
	source, err := render(ctx, s, doc, settingMapping, hand)
	if err != nil {
		return err
	}
	path := filepath.Join(descriptors, s.name+"_descriptor_gen.go")
	if err := cmdio.WriteAtomic(path, source, cmdio.NoParentDir(), cmdio.Mode(0o644)); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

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
	ctx context.Context, s surface, doc *mapping, settingMapping []byte, hand handFacts,
) ([]byte, error) {
	structName := doc.SDKStruct
	if s.section != "" {
		var err error
		if structName, err = sectionStruct(s.section, settingMapping); err != nil {
			return nil, err
		}
	}
	sdkType, sdkPackage := "ui."+structName, "unifi"
	if s.section != "" {
		sdkType, sdkPackage = "settings."+structName, "unifi/settings"
	}
	members, ok := sdkMembers(sdkPackage, structName)
	if !ok {
		return nil, fmt.Errorf("the SDK has no struct %s", sdkType)
	}
	patterns := map[string]string{}
	for wire, member := range members {
		if member.Constraint != nil {
			patterns[wire] = member.Constraint.Pattern
		}
	}
	built := s.built(ctx)
	fields, err := deriveFields(built, doc, structName, members, patterns, hand)
	if err != nil {
		return nil, err
	}

	imports := map[string]string{
		"github.com/hashicorp/terraform-plugin-framework/types":      "types",
		"oddparts.dev/terraform-provider-unifi/internal/resourcekit": "resourcekit",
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
	if s.handModel && len(fields) == 0 {
		delete(imports, "github.com/hashicorp/terraform-plugin-framework/types")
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
	patchType := cmp.Or(s.patchType, sdkType+"Patch")
	for _, f := range fields {
		f.ReadOnly = f.ReadOnly || f.Computed
		if f.ReadOnly {
			fmt.Fprintf(&b, "\t\tresourcekit.ReadOnly[%s, %s](\n", modelName, sdkType)
		}
		slice := strings.HasPrefix(optType(f.Kind), "OptSlice")
		if patched := !f.ReadOnly; patched && slice {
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
		imports[goUnifiPackage] = "ui"
		fmt.Fprintf(&b, "\t\t}, func(p *%s) *ui.%s { return &p.%s }", patchType, optType(f.Kind), f.SDK)
		if slices.Contains(s.clearZero, f.Wire) {
			fmt.Fprintf(&b, ", resourcekit.ClearZero")
		} else if s.replaces && (f.Clears || f.SuppressEmpty) {
			fmt.Fprintf(&b, ", resourcekit.ClearDelete")
		}
		fmt.Fprintf(&b, "),\n")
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
		if err := renderCRUD(&b, s, doc, modelName, sdkType, imports); err != nil {
			return nil, err
		}
	}
	if s.singleton {
		if err := renderSingleton(&b, s, doc, modelName, sdkType, imports); err != nil {
			return nil, err
		}
	}

	// The import block is rendered last, once the body has declared every
	// package it needs, then spliced ahead of the body.
	var file bytes.Buffer
	fmt.Fprintf(&file, "// Code generated by cmd/provider-spec-compiler. DO NOT EDIT.\n\npackage unifi\n\n")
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

// renderBranch emits, for a surface whose policy names a branch, a function
// setting its wires on a fresh SDK object, so the hand descriptor reads the
// policy's one copy.
func renderBranch(b *bytes.Buffer, s surface, doc *mapping, members map[string]meta.FieldMeta, sdkType string) error {
	if len(doc.Branch) == 0 {
		return nil
	}
	name := lowerCamelNaive(s.name)
	wires := branchWires(doc)
	fmt.Fprintf(b, "\n// %sBranch sets the discriminator values every %s object carries,\n", name, surfaceLabel(s))
	fmt.Fprintf(b, "// from its policy's branch.\n")
	fmt.Fprintf(b, "func %sBranch(s *%s) {\n", name, sdkType)
	for _, wire := range wires {
		member, ok := members[wire]
		if !ok {
			return fmt.Errorf("%s: branch names %q, which %s does not carry", s.name, wire, sdkType)
		}
		if member.Type != "string" {
			return fmt.Errorf("%s: branch wire %q is not a string field of %s", s.name, wire, sdkType)
		}
		fmt.Fprintf(b, "\ts.%s = new(%q)\n", member.GoName, doc.Branch[wire])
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
