package unifi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"oddparts.dev/go-unifi/unifi"
)

// A port profile stored on Network 10.6 may carry no autoneg key at all, and
// the Network 11 migration writes "autoneg": true into such a record. Read
// as false, the absent key would land in state (and in generated HCL), and
// the first plan after the migration would switch autonegotiation off. An
// absent key has to read as null; a stored false must still read as false.
func TestPortProfileAutonegReadsAnAbsentKeyAsNull(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		stored string
		want   types.Bool
	}{
		{"no autoneg key", `{"_id":"p1","name":"legacy"}`, types.BoolNull()},
		{"stored false", `{"_id":"p1","name":"legacy","autoneg":false}`, types.BoolValue(false)},
		{"stored true", `{"_id":"p1","name":"legacy","autoneg":true}`, types.BoolValue(true)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			var api unifi.PortProfile
			if err := json.Unmarshal([]byte(testCase.stored), &api); err != nil {
				t.Fatalf("decoding the stored record: %v", err)
			}
			var model portProfileKitModel
			if d := portProfileKitSpec().ToModel(context.Background(), &api, &model, "default"); d.HasError() {
				t.Fatalf("ToModel: %v", d)
			}
			if !model.Autoneg.Equal(testCase.want) {
				t.Errorf("autoneg = %#v, want %#v", model.Autoneg, testCase.want)
			}
		})
	}
}

// A null autoneg in the plan must stay off the wire, or an update to some
// other attribute would write a value the controller never stored.
func TestPortProfileAutonegNullStaysOffTheWire(t *testing.T) {
	model := portProfileKitModel{Autoneg: types.BoolNull(), Name: types.StringValue("legacy")}
	body, diags := portProfileKitSpec().PatchBody(context.Background(), &model, &portProfileKitModel{})
	if diags.HasError() {
		t.Fatalf("PatchBody: %v", diags)
	}
	if _, sent := body["autoneg"]; sent || body["name"] != "legacy" {
		t.Fatalf("a null autoneg joined the update: %v", body)
	}
}
