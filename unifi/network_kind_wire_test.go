package unifi

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

const (
	kindLAN = iota + 1
	kindWAN
	kindVPNClient
	kindVPNServer
	kindSiteVPN
	kindOpenVPNClient
)

// networkKindStore holds one network of every kind, each named after its
// place in it.
func networkKindStore() *wireCollection {
	col := networkCollection()
	for i, doc := range []map[string]any{
		{"purpose": "corporate", "name": "lan", "ip_subnet": "10.20.0.1/24"},
		{"purpose": "wan", "name": "wan", "wan_networkgroup": "WAN"},
		{"purpose": "vpn-client", "name": "client", "vpn_type": "wireguard-client"},
		{"purpose": "remote-user-vpn", "name": "server", "vpn_type": "wireguard-server"},
		{"purpose": "site-vpn", "name": "site", "vpn_type": "ipsec-vpn"},
		{"purpose": "vpn-client", "name": "openvpn", "vpn_type": "openvpn-client"},
	} {
		doc["_id"] = networkKindID(i + 1)
		col.docs = append(col.docs, doc)
	}
	return col
}

func networkKindID(n int) string { return "00000000000000000000000" + string(rune('0'+n)) }

func (r *wireResource) tryImport(t *testing.T, id string) []*tfprotov6.Diagnostic {
	t.Helper()
	imported, err := r.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
		TypeName: r.typeName, ID: id,
	})
	if err != nil {
		t.Fatalf("ImportResourceState: %v", err)
	}
	if len(imported.Diagnostics) > 0 {
		return imported.Diagnostics
	}
	read, err := r.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName: r.typeName, CurrentState: imported.ImportedResources[0].State,
		Private: imported.ImportedResources[0].Private, CurrentIdentity: imported.ImportedResources[0].Identity,
	})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	return read.Diagnostics
}

func TestNetworkImportRefusesAnotherKind(t *testing.T) {
	kinds := map[string]int{
		"unifi_network": kindLAN, "unifi_wan": kindWAN, "unifi_vpn_client": kindVPNClient,
		"unifi_vpn_server": kindVPNServer, "unifi_site_to_site_vpn": kindSiteVPN,
	}
	c := newWireController(t, networkKindStore())
	for typeName, own := range kinds {
		r := newWireResource(t, c.url, typeName)
		if got := protoErrorText(r.tryImport(t, networkKindID(own))); got != "" {
			t.Errorf("%s refuses its own kind: %s", typeName, got)
		}
		for right, other := range kinds {
			if other == own {
				continue
			}
			if got := protoErrorText(r.tryImport(t, networkKindID(other))); !strings.Contains(got, "import it as "+right) {
				t.Errorf("%s imports a network of %s: %q", typeName, right, got)
			}
		}
	}
	r := newWireResource(t, c.url, "unifi_vpn_client")
	if got := protoErrorText(r.tryImport(t, networkKindID(kindOpenVPNClient))); !strings.Contains(got, "openvpn-client") {
		t.Errorf("unifi_vpn_client imports an OpenVPN client: %q", got)
	}
}

func TestNetworkImportByNameLooksAtOneKind(t *testing.T) {
	col := networkKindStore()
	col.docs[kindLAN-1]["name"], col.docs[kindWAN-1]["name"] = "home", "home"
	c := newWireController(t, col)
	for typeName, id := range map[string]string{
		"unifi_network": networkKindID(kindLAN), "unifi_wan": networkKindID(kindWAN),
	} {
		r := newWireResource(t, c.url, typeName)
		r.importID(t, "name=home")
		r.requireAttr(t, "id", id)
		if got := protoErrorText(r.tryImport(t, "name=site")); !strings.Contains(got, typeName) {
			t.Errorf("%s imports a VPN by name: %q", typeName, got)
		}
	}
	col.docs[kindSiteVPN-1] = map[string]any{"_id": networkKindID(kindSiteVPN), "purpose": "guest", "name": "home"}
	r := newWireResource(t, c.url, "unifi_network")
	got := protoErrorText(r.tryImport(t, "name=home"))
	if !strings.Contains(got, networkKindID(kindLAN)) || !strings.Contains(got, networkKindID(kindSiteVPN)) {
		t.Errorf("two networks of one name do not name both ids: %q", got)
	}
}

// State can hold a network of another kind, from an import by an earlier
// version. A plan made without a refresh still reaches the update and delete.
func TestNetworkWritesRefuseAnotherKind(t *testing.T) {
	siteVPN := func() []*wireCollection { return []*wireCollection{siteToSiteVPNCollection()} }
	for name, tc := range map[string]struct {
		fixture wireFixture
		purpose string
	}{
		"network":  {networkFixture(networkBase()), "wan"},
		"wan":      {wanFixture(wanWith(nil)), "corporate"},
		"client":   {vpnClientFixture(vpnClientManual(nil)), "corporate"},
		"server":   {vpnServerFixture(vpnServerWireguard(nil)), "corporate"},
		"site vpn": {wireFixture{"unifi_site_to_site_vpn", siteVPN, siteToSiteVPNFull()}, "corporate"},
	} {
		t.Run(name, func(t *testing.T) {
			col, c, r := tc.fixture.apply(t)
			c.takeWrites()
			col.docs[0]["purpose"] = tc.purpose
			diags, _ := r.tryApply(t, r.config(t, merged(tc.fixture.config, map[string]any{"name": "renamed"})))
			if got := protoErrorText(diags); !strings.Contains(got, "cannot manage") {
				t.Errorf("the update is not refused: %q", got)
			}
			if got := protoErrorText(r.tryDestroy(t)); !strings.Contains(got, "cannot manage") {
				t.Errorf("the delete is not refused: %q", got)
			}
			if writes := c.takeWrites(); len(writes) > 0 {
				t.Errorf("the controller was sent %d writes", len(writes))
			}
		})
	}
}
