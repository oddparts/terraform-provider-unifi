package main

import (
	"bytes"
	"fmt"
	"text/template"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/sdkshape"
)

// singletonTemplate is the whole descriptor of a resource over an object the
// controller holds exactly one of per site: the SDK reads it by site alone
// and writes it with a masked update, and offers no create or delete. Create
// therefore adopts the stored object through the masked update, and delete
// leaves it as it is. The object's identity is its site: the v2 GET carries
// no _id, so the backend stamps the site as the id on everything it returns,
// and never sends that id back.
var singletonTemplate = template.Must(template.New("singleton").Parse(`
func {{.Stem}}KitSpec() resourcekit.Spec[{{.Model}}, {{.SDK}}] {
	return resourcekit.Spec[{{.Model}}, {{.SDK}}]{
		TypeName: "{{.Name}}",
		Subject:  "{{.Subject}}",
		IDWire:   "_id",
		New:      func() *{{.SDK}} { return &{{.SDK}}{} },
		ID:       func(m *{{.Model}}) *types.String { return &m.ID },
		Site:     func(m *{{.Model}}) *types.String { return &m.Site },
		Timeouts: func(m *{{.Model}}) *timeouts.Value { return &m.Timeouts },
		Fields:   {{.Stem}}GenFields(),
		IDIsSite: true,
		// Seeded here as well as in {{.Stem}}KitBackend, because Configure
		// binds the real Backend and a unit test calling ToModel on an
		// unconfigured spec would otherwise dereference nil.
		Backend: resourcekit.Backend[{{.SDK}}]{
			GetID: func(s *{{.SDK}}) string { return s.ID },
			SetID: func(*{{.SDK}}, string) {},
		},
{{- if .Patch}}
		Patch: {{.Stem}}PatchBackend(nil),
{{- end}}
	}
}

func {{.Stem}}KitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: {{.SchemaPackage}}.{{.Pascal}}ResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

// {{.Stem}}KitBackend binds the site's one {{.Struct}}. The SDK addresses it
// by site, so the id the kit hands over goes unused, and the site becomes the
// id of every object read or written. SetID does nothing: a masked write
// always carries _id, and the site is not the controller's to store.
func {{.Stem}}KitBackend(client *ui.ApiClient) resourcekit.Backend[{{.SDK}}] {
	bySite := func(site string, s *{{.SDK}}, err error) (*{{.SDK}}, error) {
		if err != nil {
			return nil, err
		}
		s.ID = site
		return s, nil
	}
	return resourcekit.Backend[{{.SDK}}]{
{{- if not .Patch}}
		CreateFields: func(
			ctx context.Context, site string, in *{{.SDK}}, fields ...string,
		) (*{{.SDK}}, error) {
			out, err := client.Update{{.Struct}}Fields(ctx, site, in, fields...)
			return bySite(site, out, err)
		},
{{- end}}
		Read: func(ctx context.Context, site, _ string) (*{{.SDK}}, error) {
			out, err := client.Get{{.Struct}}(ctx, site)
			return bySite(site, out, err)
		},
{{- if not .Patch}}
		UpdateFields: func(
			ctx context.Context, site string, in *{{.SDK}}, fields ...string,
		) (*{{.SDK}}, error) {
			out, err := client.Update{{.Struct}}Fields(ctx, site, in, fields...)
			return bySite(site, out, err)
		},
{{- end}}
		// The controller offers no delete; the configuration stays.
		Delete: func(context.Context, string, string) error { return nil },
		GetID:  func(s *{{.SDK}}) string { return s.ID },
		SetID:  func(*{{.SDK}}, string) {},
	}
}
{{- if .Patch}}

// {{.Stem}}PatchBackend creates by adopting the site's stored object.
func {{.Stem}}PatchBackend(client *ui.ApiClient) resourcekit.Patcher[{{.Model}}, {{.SDK}}] {
	write := func(ctx context.Context, site string, p *{{.SDK}}Patch) (*{{.SDK}}, error) {
		out, err := client.Patch{{.Struct}}(ctx, site, p)
		if err != nil {
			return nil, err
		}
		out.ID = site
		return out, nil
	}
	return resourcekit.PatchBackend[{{.Model}}, {{.SDK}}, {{.SDK}}Patch]{
		Create: func(
			ctx context.Context, site string, _ resourcekit.Change[{{.Model}}], p *{{.SDK}}Patch,
		) (*{{.SDK}}, error) {
			return write(ctx, site, p)
		},
		Patch: func(ctx context.Context, site, _ string, p *{{.SDK}}Patch) (*{{.SDK}}, error) {
			return write(ctx, site, p)
		},
	}
}
{{- end}}
`))

// renderSingleton writes the Spec/Schema/Backend trio for a site singleton.
// The shape is the SDK's, checked rather than assumed: Get and the masked
// Update exist and operate on the struct, and Create, Delete and List do not.
// An SDK that grows any of those makes the type an ordinary collection, and
// the emitter refuses until the registry says so.
func renderSingleton(
	b *bytes.Buffer, s surface, doc *mapping, sdk *sdkshape.Package, model, sdkType string,
	imports map[string]string,
) error {
	for _, verb := range []string{"Get%s", "Update%sFields"} {
		method := fmt.Sprintf(verb, doc.SDKStruct)
		if root, ok := sdk.RootFor([]string{method}); !ok || root != doc.SDKStruct {
			return fmt.Errorf("the SDK has no %s operating on %s", method, doc.SDKStruct)
		}
	}
	for _, verb := range []string{"Create", "Delete", "List"} {
		if _, ok := sdk.RootFor([]string{verb + doc.SDKStruct}); ok {
			return fmt.Errorf("the SDK has %s%s, so %s is not a site singleton", verb, doc.SDKStruct, doc.SDKStruct)
		}
	}
	members, _ := sdk.Members(doc.SDKStruct)
	if _, ok := members["_id"]; !ok {
		return fmt.Errorf("%s has no _id member to identify it by", doc.SDKStruct)
	}

	imports["context"] = "context"
	imports[goUnifiPackage] = "ui"
	imports["github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"] = "timeouts"
	schemaPackage := "resource_" + s.name
	imports["github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/"+schemaPackage] = schemaPackage

	return singletonTemplate.Execute(b, struct {
		Stem, Name, Subject, Model, SDK, Struct, Pascal, SchemaPackage string
		Patch                                                          bool
	}{
		Stem:          lowerCamelNaive(s.name),
		Name:          s.name,
		Subject:       s.subject,
		Model:         model,
		SDK:           sdkType,
		Struct:        doc.SDKStruct,
		Pascal:        camelNaive(s.name),
		SchemaPackage: schemaPackage,
		Patch:         s.patch,
	})
}
