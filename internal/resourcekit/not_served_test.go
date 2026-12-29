package resourcekit

import (
	"strings"
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
)

func TestNotServedDetailFollowsTheControllerMajor(t *testing.T) {
	for _, testCase := range []struct {
		sdkType, version string
		want             []string // empty: allowed
	}{
		{"FirewallRule", "10.6.109", nil},
		{"FirewallRule", "", nil},
		{"FirewallRule", "garbage", nil},
		{"FirewallRule", "11.0.104", []string{"Network 11", "Firewall Rule", "unifi_firewall_policy"}},
		{"FirewallRule", "12.3.4", []string{"unifi_firewall_policy"}},
		{"WLANGroup", "11.0.104", []string{"unifi_ap_group", "ap_group_ids"}},
		{"DpiApp", "11.0.104", []string{"no replacement"}},
		{"DpiGroup", "11.0.104", []string{"no replacement"}},
		{"FirewallPolicy", "11.0.104", nil},
	} {
		subject := map[string]string{"FirewallRule": "Firewall Rule"}[testCase.sdkType]
		got := NotServedDetail(subject, testCase.sdkType, testCase.version)
		if len(testCase.want) == 0 {
			if got != "" {
				t.Errorf("%s on %q: want allowed, got %q", testCase.sdkType, testCase.version, got)
			}
			continue
		}
		for _, want := range testCase.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s on %q: detail lacks %q:\n%s", testCase.sdkType, testCase.version, want, got)
			}
		}
	}
}

// A successor for a type the SDK serves again would hide a working resource
// behind a refusal; the derived list, not this table, decides what is gone.
func TestEverySuccessorNamesATypeTheSDKNoLongerServes(t *testing.T) {
	for sdkType := range successors {
		if _, ok := ui.NotServed[sdkType]; !ok {
			t.Errorf("successors names %s, which ui.NotServed no longer lists", sdkType)
		}
	}
}
