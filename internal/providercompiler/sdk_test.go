package providercompiler

import (
	"reflect"
	"strings"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

func TestNewSDKFilesFactsByReleaseAndPath(t *testing.T) {
	releases := meta.ReleaseNames
	both, newest := meta.Releases(3), meta.Releases(2)
	sdk, err := newSDK(releases, []meta.ResourceMeta{{
		Package: "unifi/settings", GoType: "Probe", Name: "SettingProbe",
		Branches: []string{"type=A", "type=B"},
		Measured: []meta.ResourceMeasured{{Releases: both, Branches: 3}},
		Fields: []meta.FieldMeta{
			{Wire: "rows", GoName: "Rows", Type: "array<object>", Struct: "ProbeRow", Fields: []meta.FieldMeta{
				{Wire: "id", GoName: "ID", Type: "string", Measured: []meta.Measured{
					{Releases: both, RequiredOnCreate: true},
				}},
			}},
			{Wire: "mode", GoName: "Mode", Type: "string", Measured: []meta.Measured{
				{Releases: newest, ReadOnly: true, Swept: true, StoredOn: 2, UISends: []string{"type=A,kind=x"}},
			}},
			{Wire: "declared", GoName: "Declared", Type: "string", Measured: []meta.Measured{{Releases: newest, DeclaredOn: 1}}},
			// The controller has it, the Go type does not.
			{Wire: "unmodelled", Measured: []meta.Measured{{Releases: both, Discarded: true}}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	older, newer := sdk.releases[0].facts, sdk.releases[1].facts
	if older.ReadOnly["SettingProbe"] != nil || !reflect.DeepEqual(newer.ReadOnly["SettingProbe"], []string{"mode"}) {
		t.Errorf("read-only = %v then %v, want mode on the newer release only", older.ReadOnly, newer.ReadOnly)
	}
	writes := newer.Writes["SettingProbe"]
	if !reflect.DeepEqual(writes.RequiredOnCreate, []string{"rows[].id"}) {
		t.Errorf("required on create = %v, want rows[].id", writes.RequiredOnCreate)
	}
	if want := map[string][]string{"mode": {"type=B"}, "declared": {"type=A"}}; !reflect.DeepEqual(writes.AppliesWhen, want) {
		t.Errorf("applies when = %v, want %v", writes.AppliesWhen, want)
	}
	if want := []map[string]string{{"type": "A", "kind": "x"}}; !reflect.DeepEqual(newer.UISendsWhen["SettingProbe"]["mode"], want) {
		t.Errorf("UI sends = %v, want %v", newer.UISendsWhen["SettingProbe"]["mode"], want)
	}

	source, err := sdk.project(policy{SDKStructs: []string{"Probe", "ProbeRow"}, SDKPackage: "unifi/settings"})
	if err != nil {
		t.Fatal(err)
	}
	if len(source.Lead.Fields) != 3 || sdk.wires["SettingProbe"]["unmodelled"] {
		t.Errorf("lead fields = %+v, want the unmodelled wire left out", source.Lead.Fields)
	}
	if len(source.Companions) != 1 || source.Companions[0].GoType != "ProbeRow" {
		t.Errorf("companions = %+v, want ProbeRow", source.Companions)
	}
}

func TestProjectRefusesAStructTheSDKDoesNotHave(t *testing.T) {
	sdk, err := LoadSDK()
	if err != nil {
		t.Fatal(err)
	}
	for want, rules := range map[string]policy{
		"names no sdk_structs":          {Resource: "unifi_probe"},
		"no type NoSuchStruct in unifi": {SDKStructs: []string{"NoSuchStruct"}},
		"no type Usg in unifi":          {SDKStructs: []string{"Usg"}},
	} {
		if _, err := sdk.project(rules); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("project() error = %v, want it to say %q", err, want)
		}
	}
}
