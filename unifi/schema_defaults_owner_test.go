package unifi

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The defaults inventory may hold only provider-owned attributes: flags such
// as allow_adoption that steer the provider and never reach the controller.
// A default on an attribute the controller stores rewrites the stored value
// whenever a configuration leaves it out, on import and update alike. Those
// defaults are create-only (unifi/createdefault), which the compiler derives
// for every controller-backed attribute.
func Test_optionalComputedDefaultsAreProviderOwned(t *testing.T) {
	want, err := os.ReadFile(goldenOptionalComputedDefaults)
	if err != nil {
		t.Fatalf("reading %s: %v", goldenOptionalComputedDefaults, err)
	}
	entries := splitNonEmpty(string(want))
	if len(entries) == 0 {
		t.Fatalf("%s lists nothing; this test would pass without checking anything", goldenOptionalComputedDefaults)
	}
	mappings := compiledMappings(t)
	for _, entry := range entries {
		resource, attribute, ok := strings.Cut(entry, ".")
		if !ok || strings.Contains(attribute, ".") {
			t.Errorf("%s: a nested attribute cannot be provider-owned; its default must be create-only", entry)
			continue
		}
		mappingName := strings.TrimPrefix(resource, "unifi_") + ".mapping.json"
		raw, ok := mappings[mappingName]
		if !ok {
			t.Errorf("%s: missing compiled mapping %s", entry, mappingName)
			continue
		}
		var mapping struct {
			ProviderOwned []struct {
				TerraformName string `json:"terraform_name"`
			} `json:"provider_owned"`
		}
		if err := json.Unmarshal(raw, &mapping); err != nil {
			t.Errorf("%s: decoding %s: %v", entry, mappingName, err)
			continue
		}
		owned := false
		for _, seam := range mapping.ProviderOwned {
			owned = owned || seam.TerraformName == attribute
		}
		if !owned {
			t.Errorf("%s has a schema Default but the controller stores it; make it create-only", entry)
		}
	}
}
