package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// What a list of another site found is imported by its identity from that site.
func TestListedIdentityImportsFromItsSite(t *testing.T) {
	for typeName, col := range map[string]*wireCollection{
		"unifi_client": {path: "/api/s/branch/rest/user", v1: true, docs: []map[string]any{
			{"_id": deviceID, "mac": "00:11:22:33:44:55", "name": "printer"},
		}},
		"unifi_dns_record": {path: "/v2/api/site/branch/static-dns", docs: []map[string]any{
			{"_id": deviceID, "key": "host.example", "record_type": "A", "value": "10.0.0.1", "enabled": true},
		}},
		"unifi_dynamic_dns": {path: "/api/s/branch/rest/" + dynamicDNSCollection, v1: true, docs: []map[string]any{
			{"_id": deviceID, "service": "dyndns", "host_name": "host.example", "interface": "wan"},
		}},
		"unifi_firewall_group": {path: "/api/s/branch/rest/firewallgroup", v1: true, docs: []map[string]any{
			{"_id": deviceID, "name": "hosts", "group_type": "address-group", "group_members": []any{"10.0.0.1"}},
		}},
		"unifi_hotspot_op": {path: "/api/s/branch/rest/hotspotop", v1: true, docs: []map[string]any{
			{"_id": deviceID, "name": "desk"},
		}},
		"unifi_hotspot_package": {path: "/api/s/branch/rest/hotspotpackage", v1: true, docs: []map[string]any{
			{"_id": deviceID, "name": "day", "trial_duration_minutes": 60},
		}},
		"unifi_vpn_server": {path: "/api/s/branch/rest/networkconf", v1: true, docs: []map[string]any{
			{"_id": deviceID, "name": "vpn", "purpose": "remote-user-vpn", "vpn_type": "l2tp-server"},
		}},
		"unifi_wireguard_peer": {path: "/v2/api/site/branch/wireguard/net1/users", batch: true, docs: []map[string]any{
			{"_id": deviceID, "name": "laptop", "network_id": "net1", "interface_ip": "10.6.0.2", "public_key": wireguardPeerPublicKey},
		}},
		"unifi_wlan": {path: "/api/s/branch/rest/wlanconf", v1: true, docs: []map[string]any{
			{"_id": deviceID, "name": "office", "security": "open"},
		}},
	} {
		t.Run(typeName, func(t *testing.T) {
			ctx := context.Background()
			// The provider's own site has none of these objects.
			r := newWireResource(t, newWireController(t, col,
				&wireCollection{path: "/v2/api/site/branch/apgroups"}, restCollection("branch", "usergroup"),
				&wireCollection{path: "/v2/api/site/branch/network-members-groups"},
				&wireCollection{path: "/v2/api/site/branch/clients/active"},
			).url, typeName)
			schemas, err := servedSchemas()
			if err != nil {
				t.Fatal(err)
			}
			typ, ok := schemas.ListResourceSchemas[typeName].ValueType().(tftypes.Object)
			if !ok {
				t.Fatalf("%s has no list resource", typeName)
			}
			values := map[string]tftypes.Value{}
			for name, attribute := range typ.AttributeTypes {
				values[name] = tftypes.NewValue(attribute, nil)
			}
			values["site"] = tftypes.NewValue(tftypes.String, "branch")
			if _, nested := values["network_id"]; nested {
				values["network_id"] = tftypes.NewValue(tftypes.String, "net1")
			}
			stream, err := checkedAs[tfprotov6.ListResourceServer](t, r.server).ListResource(ctx, &tfprotov6.ListResourceRequest{
				TypeName: typeName, Config: protoObject(t, typ, values), Limit: 10,
			})
			if err != nil {
				t.Fatal(err)
			}
			var listed []*tfprotov6.ResourceIdentityData
			for result := range stream.Results {
				requireNoProtoErrors(t, "ListResource", result.Diagnostics)
				listed = append(listed, result.Identity)
			}
			if len(listed) != 1 {
				t.Fatalf("listed %d objects, want 1", len(listed))
			}
			r.importBy(t, &tfprotov6.ImportResourceStateRequest{Identity: listed[0]})
			r.requireAttr(t, "id", deviceID)
			r.requireAttr(t, "site", "branch")
		})
	}
}

// An identity stored before it carried a site still reads, and gains nothing.
func TestIdentityWithoutASiteUpgrades(t *testing.T) {
	for typeName, version := range map[string]int64{"unifi_dns_record": 0, "unifi_dynamic_dns": 0, "unifi_client": 1} {
		t.Run(typeName, func(t *testing.T) {
			r := newWireResource(t, newWireController(t).url, typeName)
			stored := `{"id":"` + deviceID + `"}`
			if typeName == "unifi_client" {
				stored = `{"id":"` + deviceID + `","mac":"00:11:22:33:44:55"}`
			}
			if loadIdentity(t, r, communityInstance{IdentitySchemaVersion: version, Identity: []byte(stored)}) == nil {
				t.Error("the identity did not upgrade")
			}
		})
	}
}
