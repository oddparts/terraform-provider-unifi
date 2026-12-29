package providercompiler

import (
	"strings"
	"testing"

	"oddparts.dev/go-unifi/meta"
)

// A wire one release requires on create is required in the schema even when
// the other release accepts a create without it: one configuration has to
// validate against both.
func TestCompileRequiresAWireAnyReleaseRequires(t *testing.T) {
	behavior := testBehaviorReleases(t,
		map[string]any{"controller_version": "10.6.109", "writes": map[string]any{
			"DNSRecord": map[string]any{"required_on_create": []string{"key"}},
		}},
		map[string]any{"controller_version": "11.0.104", "writes": map[string]any{
			"DNSRecord": map[string]any{"required_on_create": []string{"key", "priority"}},
		}},
	)
	result, err := compileFixture(t, fixture{
		Structs:  dnsStructs(t),
		Policy:   testPolicy(t, dnsFieldNames()),
		Behavior: behavior,
	})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	for _, required := range []string{"name", "priority"} {
		if got := attributeRequiredness(t, result.ProviderCodeSpec, required); got != "required" {
			t.Errorf("attribute %q = %q, want required", required, got)
		}
	}
	if got := attributeRequiredness(t, result.ProviderCodeSpec, "ttl"); got != "optional" {
		t.Errorf("attribute ttl = %q, want optional: no release requires it", got)
	}
}

func natEmptyRelease(version string, inInterface map[string]any) map[string]any {
	return map[string]any{
		"controller_version": version,
		"empty":              map[string]any{"Nat": map[string]any{"in_interface": inInterface}},
	}
}

// Releases that agree on a wire rule yield it once.
func TestBehaviorEmptySuppressedWiresAcceptsAgreeingReleases(t *testing.T) {
	rejectedClears := map[string]any{"empty": "EMPTY-REJECTED", "omit": "OMIT-CLEARS"}
	behavior := testBehaviorReleases(t,
		natEmptyRelease("10.6.109", rejectedClears),
		natEmptyRelease("11.0.104", rejectedClears),
	)
	got, err := behaviorEmptySuppressedWires(behavior, ManagedResource, leadStruct("Nat"))
	if err != nil {
		t.Fatalf("behaviorEmptySuppressedWires() error = %v", err)
	}
	if _, ok := got["in_interface"]; !ok || len(got) != 1 {
		t.Fatalf("suppressed = %v, want {in_interface}", got)
	}
}

// A wire rule only one release measures, or that the releases disagree on,
// would put on the wire something one of them was never measured to accept.
// The compiler refuses instead of picking a side.
func TestBehaviorEmptySuppressedWiresRefusesDisagreeingReleases(t *testing.T) {
	source := leadStruct("Nat")
	for name, newer := range map[string]map[string]any{
		"different verdict": natEmptyRelease("11.0.104", map[string]any{"empty": "EMPTY-CLEARS", "omit": "OMIT-KEEPS"}),
		"unmeasured":        {"controller_version": "11.0.104", "writes": map[string]any{"Nat": map[string]any{}}},
	} {
		t.Run(name, func(t *testing.T) {
			behavior := testBehaviorReleases(t,
				natEmptyRelease("10.6.109", map[string]any{"empty": "EMPTY-REJECTED", "omit": "OMIT-CLEARS"}),
				newer,
			)
			_, err := behaviorEmptySuppressedWires(behavior, ManagedResource, source)
			if err == nil || !strings.Contains(err.Error(), "10.6.109") || !strings.Contains(err.Error(), "11.0.104") {
				t.Fatalf("error = %v, want a refusal naming both releases", err)
			}
		})
	}
}

// A release that no longer serves the type has no say in its wire rules.
func TestBehaviorEmptySuppressedWiresSkipsAReleaseThatDoesNotServeTheType(t *testing.T) {
	behavior := testBehaviorReleases(t,
		natEmptyRelease("10.6.109", map[string]any{"empty": "EMPTY-REJECTED", "omit": "OMIT-CLEARS"}),
		map[string]any{"controller_version": "11.0.104", "writes": map[string]any{
			"Nat": map[string]any{"not_served": "known-good create refused"},
		}},
	)
	got, err := behaviorEmptySuppressedWires(behavior, ManagedResource, leadStruct("Nat"))
	if err != nil {
		t.Fatalf("behaviorEmptySuppressedWires() error = %v", err)
	}
	if _, ok := got["in_interface"]; !ok {
		t.Fatalf("suppressed = %v, want the serving release's rule", got)
	}
}

// The largest minimum across releases wins.
func TestBehaviorMinItemsTakesTheLargestAcrossReleases(t *testing.T) {
	sourceFields := map[string]meta.FieldMeta{"ap_group_ids": {Wire: "ap_group_ids", Type: "array<string>"}}
	behavior := testBehaviorReleases(t,
		map[string]any{"controller_version": "10.6.109", "writes": map[string]any{
			"WLAN": map[string]any{"min_items": map[string]any{"ap_group_ids": 2}},
		}},
		map[string]any{"controller_version": "11.0.104", "writes": map[string]any{
			"WLAN": map[string]any{"min_items": map[string]any{"ap_group_ids": 1}},
		}},
	)
	got, err := behaviorMinItems(behavior, ManagedResource, leadStruct("WLAN"), sourceFields)
	if err != nil {
		t.Fatalf("behaviorMinItems() error = %v", err)
	}
	if got["ap_group_ids"] != 2 {
		t.Fatalf("min items = %v, want ap_group_ids: 2", got)
	}
}
