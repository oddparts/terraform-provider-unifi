package unifi

import (
	"strings"
	"testing"
)

func TestImportByNameRefusesTwoOfOneName(t *testing.T) {
	const first, second = "0000000000000000000000c1", "0000000000000000000000c2"
	for typeName, tc := range map[string]struct {
		collection *wireCollection
		doc        map[string]any
	}{
		"unifi_wlan":          {wlanCollection(), map[string]any{}},
		"unifi_site":          {siteCollections()[0], map[string]any{}},
		"unifi_firewall_zone": {firewallZoneCollection(), map[string]any{}},
		"unifi_network":       {networkCollection(), map[string]any{"purpose": "corporate"}},
		"unifi_wan":           {networkCollection(), map[string]any{"purpose": "wan"}},
	} {
		t.Run(typeName, func(t *testing.T) {
			tc.collection.docs = nil
			for id, name := range map[string]string{first: "home", second: "guest"} {
				tc.collection.docs = append(tc.collection.docs, merged(tc.doc, map[string]any{"_id": id, "name": name}))
			}
			r := newWireResource(t, newWireController(t, tc.collection, apGroupCollection()).url, typeName)
			if got := protoErrorText(r.tryImport(t, "name=home")); got != "" {
				t.Errorf("the only one of its name is refused: %s", got)
			}
			for _, doc := range tc.collection.docs {
				doc["name"] = "home"
			}
			got := protoErrorText(r.tryImport(t, "name=home"))
			if !strings.Contains(got, first) || !strings.Contains(got, second) {
				t.Errorf("two of one name do not name both ids: %q", got)
			}
			if got := protoErrorText(r.tryImport(t, "name=nobody")); got == "" {
				t.Error("a name that nothing has is imported")
			}
		})
	}
}
