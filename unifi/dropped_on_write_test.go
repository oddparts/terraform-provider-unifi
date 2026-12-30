package unifi

import (
	"strings"
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// The control that makes the rest mean anything: the same fields set on a
// network whose purpose does carry them must produce nothing, or a check
// that warned about everything would satisfy every must-warn case below.
func TestNothingIsReportedWhenThePurposeCarriesTheFields(t *testing.T) {
	start := "10.0.0.100"
	network := &ui.Network{
		Purpose:      new(ui.PurposeCorporate),
		DHCPDDNS1:    util.Ptr("10.0.0.1"),
		DHCPDStart:   &start,
		DHCPDEnabled: new(true),
	}
	if diags := droppedOnWrite("corporate network", network); len(diags) != 0 {
		t.Fatalf("a corporate network reported %d dropped field(s), so every case below "+
			"would pass for a check that warns unconditionally: %v", len(diags), diags)
	}
}

// The headline case. A vlan-only network carries almost no DHCP settings, and
// today the apply succeeds having sent none of them.
func TestVLANOnlyReportsTheDHCPFieldsItDiscards(t *testing.T) {
	start := "10.0.0.100"
	lease := int64(86400)
	network := &ui.Network{
		Purpose:        new(ui.PurposeVLANOnly),
		DHCPDDNS1:      util.Ptr("10.0.0.1"),
		DHCPDStart:     &start,
		DHCPDLeaseTime: &lease,
		DHCPDEnabled:   new(true),
	}
	diags := droppedOnWrite("vlan-only network", network)
	if len(diags) != 4 {
		t.Fatalf("want one warning per dropped field (4), got %d: %v", len(diags), diags)
	}
	joined := strings.Join(func() []string {
		var out []string
		for _, d := range diags {
			out = append(out, d.Detail())
		}
		return out
	}(), "\n")
	for _, name := range []string{"dhcpd_dns_1", "dhcpd_start", "dhcpd_leasetime", "dhcpd_enabled"} {
		if !strings.Contains(joined, name) {
			t.Errorf("no warning names %q; a practitioner cannot act on a warning that does "+
				"not say which attribute: %s", name, joined)
		}
	}
	for _, d := range diags {
		if d.Severity().String() != "Warning" {
			t.Errorf("severity is %s; an error would fail an apply that succeeds today",
				d.Severity())
		}
		if !strings.Contains(d.Detail(), "vlan-only network") {
			t.Errorf("the warning does not say which kind of network refuses it: %s", d.Detail())
		}
	}
}

// Only what was set: the whole scoping decision rests on this. An
// attribute the practitioner never mentioned is a zero field here, and
// warning about it would put 44 unactionable warnings on every
// vlan-only plan.
func TestAnUnsetFieldIsNotReported(t *testing.T) {
	network := &ui.Network{Purpose: new(ui.PurposeVLANOnly), DHCPDDNS1: util.Ptr("10.0.0.1")}
	diags := droppedOnWrite("vlan-only network", network)
	if len(diags) != 1 {
		t.Fatalf("want exactly the one set field reported, got %d: %v", len(diags), diags)
	}
	if !strings.Contains(diags[0].Detail(), "dhcpd_dns_1") {
		t.Errorf("the wrong field is named: %s", diags[0].Detail())
	}
}

// The limit of the method, named rather than left to be discovered:
// A false or a zero is as much a setting as any other value.
func TestAConfiguredFalseIsReported(t *testing.T) {
	network := &ui.Network{Purpose: new(ui.PurposeVLANOnly), InternetAccessEnabled: new(false), DHCPDLeaseTime: new(int64(0))}
	if diags := droppedOnWrite("vlan-only network", network); len(diags) != 2 {
		t.Errorf("reported %v, want the false and the zero", diags)
	}
	network = &ui.Network{Purpose: new(ui.PurposeSiteVPN), IPSecPfs: new(false)}
	if diags := droppedOnWrite("site-to-site VPN", network); len(diags) != 0 {
		t.Errorf("reported %v, though the false is sent", diags)
	}
}

// An object the encoder refuses entirely reports nothing rather than
// everything: a Network with no Purpose fails to marshal, and the write itself
// will say so far more clearly than 273 warnings would.
func TestAnUnencodableObjectIsSilent(t *testing.T) {
	if diags := droppedOnWrite("network", &ui.Network{DHCPDDNS1: util.Ptr("10.0.0.1")}); len(diags) != 0 {
		t.Fatalf("an unencodable object produced %d warning(s): %v", len(diags), diags)
	}
}

// emptyIfUnset sends a pointer to "" for an attribute the configuration
// leaves null, so every null in a generated config reached here as "set".
// An empty value has nothing to lose.
func TestAnEmptyPointerIsNotReportedAsDropped(t *testing.T) {
	empty := ""
	network := &ui.Network{
		Purpose:           new(ui.PurposeCorporate),
		DHCPDWPAdUrl:      &empty,
		DHCPDBootFilename: &empty,
		DHCPDTFTPServer:   &empty,
		DHCPDEnabled:      new(true),
	}
	if diags := droppedOnWrite("corporate network", network); len(diags) != 0 {
		t.Fatalf("empty values were reported as dropped: %v", diags)
	}
}
