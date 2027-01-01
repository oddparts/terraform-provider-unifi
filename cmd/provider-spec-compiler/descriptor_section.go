package main

import (
	"bytes"
	"text/template"
)

// mirrorSectionTemplate is the whole descriptor a plain-mirror settings
// section needs: a Spec over the generated field list, a Backend whose Read
// is the typed GetSetting, a Patch, and the Section binding them to one
// settingResourceModel member. A section with a hook, a sibling document or a
// conditional write is not a mirror and keeps its hand descriptor.
var mirrorSectionTemplate = template.Must(template.New("mirror").Parse(`
// {{.Stem}}KitSpec is the {{.Section}} section's Spec: the generated field
// list over {{.SDK}}, with no hook and no conditional write.
func {{.Stem}}KitSpec() resourcekit.Spec[{{.Model}}, {{.SDK}}] {
	return resourcekit.Spec[{{.Model}}, {{.SDK}}]{
		TypeName: "{{.TypeName}}",
		Subject:  "{{.Subject}}",
		New:      func() *{{.SDK}} { return &{{.SDK}}{} },
		Fields:   {{.Fields}}(),
		Patch:    settingPatcher[{{.Model}}, {{.SDK}}, {{.SDK}}Patch](nil),
	}
}

// {{.Stem}}KitSection builds the {{.Section}} entry for settingResource's
// Sections, bound to client via settingKitSections.
func {{.Stem}}KitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	return settingSection[{{.Model}}, {{.SDK}}, {{.SDK}}Patch](
		"{{.Section}}",
		func(m *settingResourceModel) *types.Object { return &m.{{.Member}} },
		func(m *settingResourceModel, o types.Object) { m.{{.Member}} = o },
		{{.Stem}}AttrTypes, {{.Stem}}KitSpec(), client,
	)
}
`))

// renderMirrorSection writes the Spec/Section pair for a section
// whose every varying token the pipeline already holds: the SDK struct from
// the mapping artifact, the model and attr-type map from the emitted half,
// the settingResourceModel member from the section name, and Subject from
// the registry -- the one string a schema cannot spell ("DoH", "NetFlow").
func renderMirrorSection(b *bytes.Buffer, s surface, model, sdkType string, imports map[string]string) error {
	imports[goUnifiPackage] = "ui"
	return mirrorSectionTemplate.Execute(b, struct {
		Stem, Section, TypeName, Subject, Model, SDK, Fields, Member string
	}{
		Stem:     lowerCamelNaive(s.section),
		Section:  s.section,
		TypeName: s.name,
		Subject:  s.subject,
		Model:    model,
		SDK:      sdkType,
		Fields:   lowerCamelNaive(s.name) + "GenFields",
		Member:   camelNaive(s.section),
	})
}
