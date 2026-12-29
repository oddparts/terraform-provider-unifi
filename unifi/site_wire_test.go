package unifi

import (
	"reflect"
	"testing"
)

const (
	siteSlug = "k3x9q1zt"
	siteID   = "000000000000000000000002"
)

// siteCollections answers the site manager's commands. add-site goes to the
// default site and update-site to the site it changes; both answer with it.
func siteCollections() []*wireCollection {
	sites := &wireCollection{
		path: "/api/self/sites", writes: "/api/s/default/cmd/sitemgr", v1: true,
		docs: []map[string]any{{"_id": "000000000000000000000001", "name": "default", "desc": "Default"}},
		store: func(body map[string]any) {
			delete(body, "cmd")
			body["name"] = siteSlug
		},
	}
	return []*wireCollection{sites, {
		path: "/api/s/" + siteSlug + "/cmd/sitemgr", v1: true, docs: []map[string]any{{}},
		store: func(body map[string]any) {
			delete(body, "cmd")
			body["name"] = siteSlug
			sites.docs[1]["desc"] = body["desc"]
		},
	}}
}

func siteScenarios() map[string]wireScenario {
	return map[string]wireScenario{"site": {steps: []wireStep{
		{"create", map[string]any{"description": "Branch office"}},
		{"change the description", map[string]any{"description": "Warehouse"}},
	}}, "site_empty": {steps: []wireStep{{"create with an empty description", map[string]any{"description": ""}}}}}
}

func TestSiteWire(t *testing.T) {
	runWireScenarios(t, "unifi_site", siteCollections, siteScenarios())
}

func TestSiteWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_site", nil, siteScenarios())
}

func siteFixture() wireFixture {
	return wireFixture{"unifi_site", siteCollections, map[string]any{"description": "Branch office"}}
}

func TestSiteImportThenEmptyPlan(t *testing.T) {
	for _, handle := range []string{siteID, siteSlug, "name=" + siteSlug} {
		t.Run(handle, func(t *testing.T) { siteFixture().requireImport(t, handle) })
	}
}

func TestSiteDriftIsSeen(t *testing.T) {
	siteFixture().requireDriftSeen(t, "description", map[string]any{"desc": "Somewhere else"})
}

// The update goes to the slug in state, which a new description never changes.
func TestSiteUpdateAfterARefreshKeepsTheAddress(t *testing.T) {
	_, c, r := siteFixture().apply(t)
	r.refresh(t)
	r.requireAttr(t, "name", siteSlug)
	r.apply(t, map[string]any{"description": "Warehouse"})
	r.requireAttr(t, "name", siteSlug)
	r.requireAttr(t, "id", siteID)
	if writes := c.takeWrites(); len(writes) != 1 || writes[0].Path != "/api/s/"+siteSlug+"/cmd/sitemgr" {
		t.Errorf("the update sent %v", writes)
	}
}

func TestSiteDestroy(t *testing.T) {
	_, c, r := siteFixture().apply(t)
	r.destroy(t)
	want := []wireRequest{{
		Method: "POST", Path: "/api/s/default/cmd/sitemgr", Body: map[string]any{"cmd": "delete-site", "site": siteID},
	}}
	if writes := c.takeWrites(); !reflect.DeepEqual(writes, want) {
		t.Errorf("the destroy sent %v, want %v", writes, want)
	}
}
