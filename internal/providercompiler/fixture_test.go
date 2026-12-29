package providercompiler

import (
	"encoding/json"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

// fixture is a surface over invented SDK structs: the structs and the policy
// as JSON, and what each release measured.
type fixture struct {
	Structs  []byte
	Policy   []byte
	Behavior []behaviorRelease
	// SDK stands in for Structs where a test compiles a real struct.
	SDK            *SDK
	MappingReports map[string][]byte
}

type fixtureStruct struct {
	Struct         string         `json:"struct"`
	SchemaResource string         `json:"schema_resource"`
	Fields         []fixtureField `json:"fields"`
}

type fixtureField struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Pointer      bool   `json:"pointer"`
	Sensitive    bool   `json:"sensitive"`
	EmbeddedFrom string `json:"embedded_from"`
	Lifecycle    struct {
		Since string `json:"since"`
		Until string `json:"until"`
	} `json:"lifecycle"`
	Constraint *meta.Constraint `json:"constraint"`
	Fields     []fixtureField   `json:"fields"`
}

func (s fixtureStruct) meta() meta.ResourceMeta {
	name := s.SchemaResource
	if name == "" {
		name = s.Struct
	}
	return meta.ResourceMeta{Package: "unifi", GoType: s.Struct, Name: name, Fields: fixtureFields(s.Fields)}
}

func fixtureFields(fields []fixtureField) []meta.FieldMeta {
	var out []meta.FieldMeta
	for _, field := range fields {
		out = append(out, meta.FieldMeta{
			Wire: field.Name, GoName: field.Name, Type: field.Type, Pointer: field.Pointer,
			Sensitive: field.Sensitive, Embedded: field.EmbeddedFrom,
			Since: field.Lifecycle.Since, Until: field.Lifecycle.Until, Fields: fixtureFields(field.Fields),
			Constraint: field.Constraint,
		})
	}
	return out
}

// testSDKTypes are types the fixtures' facts may name without a struct.
var testSDKTypes = []string{"GlobalConfigNetwork", "Network", "SettingMdns", "Widget"}

// compileFixture compiles f, naming its structs in the policy.
func compileFixture(t *testing.T, f fixture) (Result, error) {
	t.Helper()
	sdk := f.SDK
	if sdk == nil {
		var document struct {
			Resource   fixtureStruct   `json:"resource"`
			Companions []fixtureStruct `json:"companions"`
		}
		if err := json.Unmarshal(f.Structs, &document); err != nil {
			t.Fatal(err)
		}
		if document.Resource.Struct == "" {
			document.Resource.Struct = "Probe"
		}
		var names []string
		var resources []meta.ResourceMeta
		for _, s := range append([]fixtureStruct{document.Resource}, document.Companions...) {
			names = append(names, s.Struct)
			resources = append(resources, s.meta())
		}
		var err error
		if sdk, err = newSDK(nil, resources); err != nil {
			t.Fatal(err)
		}
		var rules map[string]any
		if err := json.Unmarshal(f.Policy, &rules); err != nil {
			t.Fatal(err)
		}
		rules["sdk_structs"] = names
		f.Policy = mustJSON(t, rules)
	}
	for _, name := range testSDKTypes {
		if _, ok := sdk.wires[name]; !ok {
			sdk.wires[name] = map[string]bool{}
		}
	}
	sdk.releases = f.Behavior
	return Compile(CompileInput{Policy: f.Policy, SDK: sdk, MappingReports: f.MappingReports})
}

// testBehavior is one release that measured writes' create-required wires.
func testBehavior(t *testing.T, writes map[string][]string) []behaviorRelease {
	t.Helper()
	entries := map[string]any{}
	for structName, wires := range writes {
		entries[structName] = map[string]any{"required_on_create": wires}
	}
	return testBehaviorReleases(t, map[string]any{"controller_version": "10.6.101", "writes": entries})
}

// testBehaviorReleases decodes one release's facts from each body, oldest
// first.
func testBehaviorReleases(t *testing.T, bodies ...map[string]any) []behaviorRelease {
	t.Helper()
	var releases []behaviorRelease
	for _, body := range bodies {
		version, _ := body["controller_version"].(string)
		release := behaviorRelease{release: version}
		if err := json.Unmarshal(mustJSON(t, body), &release.facts); err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	return releases
}

// leadStruct is a projection of one invented struct.
func leadStruct(name string, fields ...meta.FieldMeta) projection {
	return projection{Lead: meta.ResourceMeta{Package: "unifi", GoType: name, Name: name, Fields: fields}}
}
