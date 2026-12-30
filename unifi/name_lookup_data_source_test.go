package unifi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestDataSourceByNameRefusesTwoOfOneName(t *testing.T) {
	const rest = "/api/s/default/rest/"
	for name, tc := range map[string]struct {
		source  func() datasource.DataSource
		path    string
		nameKey string
	}{
		"unifi_ap_group":        {NewAPGroupDataSource, "/v2/api/site/default/apgroups", "name"},
		"unifi_client_qos_rate": {NewClientQosRateDataSource, rest + "usergroup", "name"},
		"unifi_dns_record":      {NewDNSRecordDataSource, "/v2/api/site/default/static-dns", "key"},
		"unifi_port_profile":    {NewPortProfileDataSource, rest + "portconf", "name"},
		"unifi_radius_profile":  {NewRadiusProfileDataSource, rest + "radiusprofile", "name"},
		"unifi_radius_user":     {NewRadiusUserDataSource, rest + "account", "name"},
		"unifi_network":         {NewNetworkDataSource, rest + "networkconf", "name"},
	} {
		t.Run(name, func(t *testing.T) {
			// The WAN comes first, where a LAN of the same name may be meant.
			col := &wireCollection{path: tc.path, v1: strings.HasPrefix(tc.path, rest), docs: []map[string]any{
				{"_id": "id-1", tc.nameKey: "home", "purpose": "wan"},
				{"_id": "id-2", tc.nameKey: "home", "purpose": "corporate"},
				{"_id": "id-3", tc.nameKey: "backup", "purpose": "wan"},
				{"_id": "id-4", tc.nameKey: "office", "purpose": "corporate"},
			}}
			collections := []*wireCollection{col}
			if name == "unifi_port_profile" {
				collections = append(collections, portProfileNetworks())
			}
			client := lookupClient(t, collections...)
			_, got := lookupRead(t, tc.source, client, map[string]string{"name": "home"})
			want := []string{"Ambiguous", "id-1", "id-2"}
			if name == "unifi_network" {
				want = append(want, "id-1 (wan)", "id-2 (corporate)")
			}
			for _, part := range want {
				if !strings.Contains(got, part) {
					t.Errorf("error %q does not contain %q", got, part)
				}
			}
			for i, unique := range []string{"backup", "office"} {
				state, got := lookupRead(t, tc.source, client, map[string]string{"name": unique})
				var id types.String
				state.GetAttribute(t.Context(), path.Root("id"), &id)
				if want := fmt.Sprintf("id-%d", i+3); got != "" || id.ValueString() != want {
					t.Errorf("%s is %s, want %s: %s", unique, id, want, got)
				}
			}
			if _, got := lookupRead(t, tc.source, client, map[string]string{"name": "nobody"}); !strings.Contains(got, "Not Found") {
				t.Errorf("a name that nothing has gives %q", got)
			}
		})
	}
}
