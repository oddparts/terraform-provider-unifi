package quirks

import (
	"reflect"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

func TestForAnswersEveryVersion(t *testing.T) {
	for version, like := range map[string]string{
		"10.6.109": "10.6.109", "11.1.61": "11.1.61", "11.0.104": "11.1.61",
		"12.0.1": "11.1.61", "9.5.21": "10.6.109", "": "10.6.109", "beta": "10.6.109",
	} {
		want, err := meta.QuirksFor(like)
		if err != nil {
			t.Fatal(err)
		}
		if got := For(version); !reflect.DeepEqual(got, want) {
			t.Errorf("For(%q) = %+v, want %s's %+v", version, got, like, want)
		}
	}
}
