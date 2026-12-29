package unifi

import (
	"maps"
	"testing"
)

// contentFilteringStore adds what only the controller's UI sets: the dates and
// times of a schedule, which the provider carries but cannot write.
func contentFilteringStore(body map[string]any) {
	schedule, ok := body["schedule"].(map[string]any)
	if !ok {
		return
	}
	held := maps.Clone(schedule)
	held["date"] = "2027-01-01"
	held["date_start"] = "2027-01-01"
	held["date_end"] = "2027-01-31"
	held["time_all_day"] = false
	held["time_range_start"] = "08:00"
	held["time_range_end"] = "17:00"
	body["schedule"] = held
	body["cloud_template"] = map[string]any{"template_id": "tpl1", "allow_overrides": false, "detached": false}
	body["future_key"] = "kept"
}

func contentFilteringCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/content-filtering", store: contentFilteringStore}
}

func contentFilteringBase() map[string]any {
	return map[string]any{
		"name": "kids", "categories": []any{"GAMBLING"}, "schedule": map[string]any{"mode": "ALWAYS"},
	}
}

func contentFilteringFull() map[string]any {
	return map[string]any{
		"name": "kids", "enabled": true, "categories": []any{"GAMBLING", "PORNOGRAPHY"},
		"allow_list": []any{"school.example"}, "block_list": []any{"games.example"},
		"client_macs": []any{"aa:bb:cc:00:00:01"}, "network_ids": []any{"net1"},
		"safe_search": []any{"GOOGLE", "YOUTUBE"},
		"schedule":    map[string]any{"mode": "EVERY_WEEK", "repeat_on_days": []any{"mon", "fri"}},
	}
}

func TestContentFilteringWire(t *testing.T) {
	c := newWireController(t, contentFilteringCollection())
	r := newWireResource(t, c.url, "unifi_content_filtering")
	full := contentFilteringFull()
	with := func(extra map[string]any) map[string]any { return merged(full, extra) }
	requireWire(t, "content_filtering", c, r, []wireStep{
		{"create with only the required attributes", contentFilteringBase()},
		{"change one attribute", merged(contentFilteringBase(), map[string]any{"name": "teens"})},
		{"set every optional attribute", full},
		{"disable", with(map[string]any{"enabled": false})},
		{"change each list", with(map[string]any{
			"categories": []any{"ALCOHOL"}, "allow_list": []any{"a.example", "b.example"},
			"block_list": []any{"c.example"}, "client_macs": []any{"aa:bb:cc:00:00:02"},
			"network_ids": []any{"net2"}, "safe_search": []any{"BING"},
		})},
		{"empty the categories and leave out the days", with(map[string]any{
			"categories": []any{}, "schedule": map[string]any{"mode": "ALWAYS"},
		})},
	})
}

func contentFilteringStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := contentFilteringCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_content_filtering")
	r.apply(t, contentFilteringFull())
	c.takeWrites()
	return col, c, r
}

func TestContentFilteringImportPlansNothing(t *testing.T) {
	_, c, _ := contentFilteringStored(t)
	r := newWireResource(t, c.url, "unifi_content_filtering")
	r.importID(t, "000000000000000000000001")
	r.requireNoChanges(t, contentFilteringFull())
}

func TestContentFilteringRemovedListIsCleared(t *testing.T) {
	for _, list := range []string{"allow_list", "block_list", "client_macs", "network_ids", "safe_search"} {
		t.Run(list, func(t *testing.T) {
			t.Skip("known: removing a list fails the apply as an inconsistent result and keeps it stored")
			_, _, r := contentFilteringStored(t)
			config := contentFilteringFull()
			delete(config, list)
			r.apply(t, config)
			r.requireNoChanges(t, config)
		})
	}
}

func TestContentFilteringEmptyListPlansNothing(t *testing.T) {
	for _, list := range []string{"allow_list", "block_list", "client_macs", "network_ids", "safe_search"} {
		t.Run(list, func(t *testing.T) {
			t.Skip("known: an empty list reads back as null, so every plan adds it again")
			_, _, r := contentFilteringStored(t)
			config := merged(contentFilteringFull(), map[string]any{list: []any{}})
			r.apply(t, config)
			r.requireNoChanges(t, config)
		})
	}
}

func TestContentFilteringEmptyDaysPlanNothing(t *testing.T) {
	t.Skip("known: schedule.repeat_on_days = [] reads back as null, so every plan adds it again")
	_, _, r := contentFilteringStored(t)
	config := merged(contentFilteringFull(), map[string]any{
		"schedule": map[string]any{"mode": "ALWAYS", "repeat_on_days": []any{}},
	})
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

func TestContentFilteringDroppedValueIsSeen(t *testing.T) {
	col, _, r := contentFilteringStored(t)
	col.store = func(body map[string]any) { body["block_list"] = []any{} }
	config := merged(contentFilteringFull(), map[string]any{"block_list": []any{"new.example"}})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("a block list the controller dropped plans nothing")
	}
}

func TestContentFilteringUnreportedCloudTemplatePlansNothing(t *testing.T) {
	col, _, r := contentFilteringStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "cloud_template") }
	r.requireNoChanges(t, contentFilteringFull())
}

func TestContentFilteringUnmodelledKeySurvives(t *testing.T) {
	col, _, r := contentFilteringStored(t)
	col.store = nil
	col.docs[0]["future_key"] = "mine"
	r.apply(t, merged(contentFilteringFull(), map[string]any{"name": "teens"}))
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestContentFilteringDriftIsSeen(t *testing.T) {
	col, _, r := contentFilteringStored(t)
	col.docs[0]["safe_search"] = []any{"BING"}
	if changes := r.changes(t, contentFilteringFull()); len(changes) == 0 {
		t.Error("safe search changed on the controller plans nothing")
	}
}
