package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/sdkshape"
)

func TestDeriveKindCoversScalars(t *testing.T) {
	tests := []struct {
		structural, terraform, structName string
		pointer                           bool
		want                              string
	}{
		{"string", "string", "DNSRecord", true, "StringField"},
		{"string", "string", "Network", true, "StringPtrField"},
		{"bool", "bool", "Network", true, "BoolField"},
		{"bool", "bool", "Network", false, "BoolValueField"},
		{"int64", "int64", "DNSRecord", true, "Int64PtrField"},
		{"object", "single_nested", "DNSRecord", true, ""},
	}
	for _, test := range tests {
		f := mappingField{StructuralType: test.structural, TerraformType: test.terraform}
		if got := deriveKind(f, test.structName, test.pointer); got != test.want {
			t.Errorf("deriveKind(%s/%s, %s) = %q, want %q",
				test.structural, test.terraform, test.structName, got, test.want)
		}
	}
}

func TestRenderBranchSetsEachWireFromThePolicy(t *testing.T) {
	members := map[string]sdkshape.Member{
		"purpose":  {GoName: "Purpose", String: true},
		"vpn_type": {GoName: "VPNType", String: true},
		"enabled":  {GoName: "Enabled"},
	}
	doc := &mapping{Branch: map[string]string{"vpn_type": "wireguard-client", "purpose": "vpn-client"}}
	var b bytes.Buffer
	if err := renderBranch(&b, surface{name: "vpn_client"}, doc, members, "ui.Network"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`s.Purpose = new("vpn-client")`,
		`s.VPNType = new("wireguard-client")`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("rendered branch lacks %q:\n%s", want, b.String())
		}
	}

	doc.Branch = map[string]string{"enabled": "true"}
	if err := renderBranch(&b, surface{name: "vpn_client"}, doc, members, "ui.Network"); err == nil {
		t.Error("renderBranch() accepted a branch wire that is not a string field")
	}
	b.Reset()
	if err := renderBranch(&b, surface{name: "vpn_client"}, &mapping{}, members, "ui.Network"); err != nil || b.Len() != 0 {
		t.Errorf("renderBranch() with no branch wrote %q (err %v), want nothing", b.String(), err)
	}
}

// The patch flag moves a generated surface off every masked write.
func TestEmitWritesThePatch(t *testing.T) {
	sdk, err := sdkshape.Load(goUnifiPackage, goUnifiSettingsPackage)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"dhcp_option": {
			"func(p *ui.DHCPOptionPatch) *ui.Opt[string] { return &p.Code }),",
			"func(p *ui.DHCPOptionPatch) *ui.Opt[int64] { return &p.Width }, resourcekit.ClearDelete),",
			"Patch: dhcpOptionPatchBackend(nil),",
			"client.PatchDHCPOption,",
		},
		"site_to_site_vpn": {
			"func(p *ui.SiteVPNPatch) *ui.Opt[bool] { return &p.IPSecPfs }",
		},
		"vpn_client": {
			"func(p *ui.VPNClientPatch) *ui.Opt[bool] { return &p.VPNClientPullDNS }",
		},
		"setting_country": {
			"func(p *settings.CountryPatch) *ui.Opt[int64] { return &p.Code }),",
			"spec.Patch = settingPatcher[settingCountryModel, settings.Country, settings.CountryPatch](client)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			at := slices.IndexFunc(surfaces, func(s surface) bool { return s.name == name })
			s := surfaces[at]
			s.patch, s.replaces = true, s.section == ""
			dir := t.TempDir()
			if err := emit(t.Context(), s, sdk, filepath.Join("..", "..", "provider-codegen", "generated"), dir); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, name+"_descriptor_gen.go"))
			if err != nil {
				t.Fatal(err)
			}
			source := string(raw)
			for _, line := range want {
				if !strings.Contains(source, line) {
					t.Errorf("the generated file lacks %q:\n%s", line, source)
				}
			}
			if strings.Contains(source, "UpdateFields") || strings.Contains(source, "UpdateDHCPOptionFields") {
				t.Error("the generated file still makes a masked write")
			}
		})
	}
}
