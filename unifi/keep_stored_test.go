package unifi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type keepItem struct {
	Name  *string     `json:"name,omitempty"`
	Zone  *string     `json:"zone,omitempty"`
	Date  *string     `json:"date,omitempty"`
	Alert *keepItem   `json:"alert,omitempty"`
	Keys  []*keepItem `json:"keys,omitempty"`
}

type keepPatch struct {
	Items []keepItem `json:"items,omitempty"`
	One   *keepItem  `json:"one,omitempty"`
}

func TestKeepStored(t *testing.T) {
	rules := keepRules{"items": {by: "name", besides: "date"}, "items.keys": {by: "name"}}
	for name, tc := range map[string]struct {
		sent, stored, want string
		lost               bool
	}{
		"a reorder keeps each element's own": {
			sent:   `{"items":[{"name":"b"},{"name":"a","zone":"z"}]}`,
			stored: `{"items":[{"name":"a","x":1},{"name":"b","x":2}]}`,
			want:   `{"items":[{"name":"b","x":2},{"name":"a","zone":"z","x":1}]}`,
		},
		"a new element gets nothing": {
			sent:   `{"items":[{"name":"c"},{"name":"b"}]}`,
			stored: `{"items":[{"name":"a","x":1},{"name":"b","x":2}]}`,
			want:   `{"items":[{"name":"c"},{"name":"b","x":2}]}`,
		},
		"a removed member stays removed": {
			sent:   `{"items":[{"name":"a"}]}`,
			stored: `{"items":[{"name":"a","zone":"z","date":"today"}]}`,
			want:   `{"items":[{"name":"a","date":"today"}]}`,
		},
		"nested elements": {
			sent:   `{"items":[{"name":"a","alert":{"zone":"y"},"keys":[{"name":"2"},{"name":"1"}]}]}`,
			stored: `{"items":[{"name":"a","alert":{"zone":"z","x":1},"keys":[{"name":"1","x":1},{"name":"2","x":2}]}]}`,
			want:   `{"items":[{"name":"a","alert":{"zone":"y","x":1},"keys":[{"name":"2","x":2},{"name":"1","x":1}]}]}`,
		},
		"an object": {
			sent: `{"one":{"name":"a"}}`, stored: `{"one":{"name":"b","x":1}}`, want: `{"one":{"name":"a","x":1}}`,
		},
		"one name, told apart by the rest": {
			sent:   `{"items":[{"name":"a","zone":"2"},{"name":"a","zone":"1"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","x":1},{"name":"a","zone":"2","x":2}]}`,
			want:   `{"items":[{"name":"a","zone":"2","x":2},{"name":"a","zone":"1","x":1}]}`,
		},
		"a second of one name": {
			sent:   `{"items":[{"name":"a","zone":"1"},{"name":"a","zone":"3"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","x":1}]}`,
			want:   `{"items":[{"name":"a","zone":"1","x":1},{"name":"a","zone":"3"}]}`,
		},
		"one name and a change": {
			sent:   `{"items":[{"name":"a","zone":"1"},{"name":"a","zone":"3"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","x":1},{"name":"a","zone":"2","x":2}]}`,
			want:   `{"items":[{"name":"a","zone":"1","x":1},{"name":"a","zone":"3","x":2}]}`,
		},
		"one name and two changes": {
			sent:   `{"items":[{"name":"a","zone":"3"},{"name":"a","zone":"4"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","x":1},{"name":"a","zone":"2","x":2}]}`,
			lost:   true,
		},
		"one name and two changes, nested": {
			sent:   `{"items":[{"name":"a","zone":"3"},{"name":"a","zone":"4"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","alert":{"x":1}},{"name":"a","zone":"2"}]}`,
			lost:   true,
		},
		"one name and two changes, nothing hidden": {
			sent:   `{"items":[{"name":"a","zone":"3"},{"name":"a","zone":"4"}]}`,
			stored: `{"items":[{"name":"a","zone":"1"},{"name":"a","zone":"2"}]}`,
			want:   `{"items":[{"name":"a","zone":"3"},{"name":"a","zone":"4"}]}`,
		},
		"one name and two changes, hidden alike": {
			sent:   `{"items":[{"name":"a","zone":"3"},{"name":"a","zone":"4"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","x":1},{"name":"a","zone":"2","x":1}]}`,
			want:   `{"items":[{"name":"a","zone":"3","x":1},{"name":"a","zone":"4","x":1}]}`,
		},
		"a removal takes what was hidden": {
			sent:   `{"items":[{"name":"a","zone":"1"}]}`,
			stored: `{"items":[{"name":"a","zone":"2","x":2},{"name":"a","zone":"1","x":1}]}`,
			want:   `{"items":[{"name":"a","zone":"1","x":1}]}`,
		},
		"a changed one and a new one": {
			sent:   `{"items":[{"name":"a","zone":"3"},{"name":"a","zone":"4"}]}`,
			stored: `{"items":[{"name":"a","zone":"1","x":1}]}`,
			lost:   true,
		},
		"twins that differ in what is hidden": {
			sent:   `{"items":[{"name":"a"},{"name":"a"}]}`,
			stored: `{"items":[{"name":"a","x":1},{"name":"a","x":2}]}`,
			want:   `{"items":[{"name":"a","x":1},{"name":"a","x":2}]}`,
		},
		"one of two such twins leaves": {
			sent:   `{"items":[{"name":"a"}]}`,
			stored: `{"items":[{"name":"a","x":1},{"name":"a","x":2}]}`,
			lost:   true,
		},
		"twins that do not": {
			sent:   `{"items":[{"name":"a"},{"name":"a"}]}`,
			stored: `{"items":[{"name":"a","x":1},{"name":"a","x":1}]}`,
			want:   `{"items":[{"name":"a","x":1},{"name":"a","x":1}]}`,
		},
		"a masked secret": {
			sent:   `{"items":[{"name":"a"}]}`,
			stored: `{"items":[{"name":"a","x":1,"x_key":"********"}]}`,
			lost:   true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			read := func(text string) (object jsonObject) {
				if err := json.Unmarshal([]byte(text), &object); err != nil {
					t.Fatal(err)
				}
				return object
			}
			sent := read(tc.sent)
			err := rules.keep(reflect.TypeFor[keepPatch](), sent, read(tc.stored))
			if (err != nil) != tc.lost {
				t.Errorf("returns %v, want an error: %v", err, tc.lost)
			}
			if err == nil && !reflect.DeepEqual(sent, read(tc.want)) {
				t.Errorf("sends %v, want %s", sent, tc.want)
			}
		})
	}
}

// Through the provider: a reorder with a change, and two servers that only
// their secrets tell apart.
func TestListElementsKeepTheirOwn(t *testing.T) {
	col, _, r := radiusProfileTrap().start(t)
	apply := func(servers ...any) string {
		diags, _ := r.tryApply(t, r.config(t, map[string]any{"name": "corp", "auth_server": servers}))
		var warnings []string
		for _, d := range diags {
			warnings = append(warnings, d.Summary)
		}
		return strings.Join(warnings, ", ")
	}
	stored := func() (servers []map[string]any) {
		for _, server := range col.docs[0]["auth_servers"].([]any) { //nolint:forcetypeassert // written above
			servers = append(servers, server.(map[string]any)) //nolint:forcetypeassert // as above
		}
		return servers
	}
	a, b := radiusProfileServer("10.0.0.5", nil), radiusProfileServer("10.0.0.6", nil)
	apply(a, b)
	stored()[0]["future_key"], stored()[1]["future_key"] = "a", "b"

	if warned := apply(merged(b, map[string]any{"secret": "battery-staple"}), a); warned != "" {
		t.Errorf("a reorder reports %s", warned)
	}
	if got := stored(); got[0]["future_key"] != "b" || got[1]["future_key"] != "a" {
		t.Errorf("the servers are %v after a reorder", got)
	}

	apply(a, merged(a, map[string]any{"secret": "battery-staple"}))
	stored()[0]["future_key"], stored()[1]["future_key"] = "a", "b"
	if failed := apply(a, merged(a, map[string]any{"secret": "one"})); failed != "" {
		t.Errorf("rotating one secret reports %s", failed)
	}
	before := fmt.Sprint(col.docs)
	failed := apply(merged(a, map[string]any{"secret": "two"}), merged(a, map[string]any{"secret": "three"}))
	if failed != "Error Updating RADIUS Profile" {
		t.Errorf("servers that cannot be told apart report %q", failed)
	}
	if got := fmt.Sprint(col.docs); got != before {
		t.Error("a refused update changed what is stored")
	}
}
