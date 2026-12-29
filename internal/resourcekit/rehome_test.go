package resourcekit

import (
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

func TestUniqueMatch(t *testing.T) {
	objects := []kitSDK{{ID: "a", Name: new("lan")}, {ID: "b", Name: new("iot")}, {ID: "c", Name: new("iot")}}
	byName := func(name string) func(*kitSDK) bool {
		return func(s *kitSDK) bool { return util.OrZero(s.Name) == name }
	}
	if got, err := UniqueMatch(objects, `name "lan"`, byName("lan")); err != nil || got == nil || got.ID != "a" {
		t.Errorf("one match: got %+v, %v", got, err)
	}
	if got, err := UniqueMatch(objects, `name "wan"`, byName("wan")); err != nil || got != nil {
		t.Errorf("no match: got %+v, %v; want nil, nil", got, err)
	}
	if got, err := UniqueMatch(objects, `name "iot"`, byName("iot")); err == nil || got != nil {
		t.Errorf("two matches: got %+v, %v; want an error", got, err)
	}
}
