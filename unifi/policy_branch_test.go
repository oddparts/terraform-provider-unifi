package unifi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// branchSurfaceObjects builds the object each branch-declaring surface's
// descriptor creates, keyed by policy file prefix. The emitter generates the
// branch values from the policy, but the hand descriptor applies them.
var branchSurfaceObjects = map[string]func() any{
	"vpn_client": func() any { return newVPNClient() },
}

// TestPolicyBranchMatchesTheDescriptor holds every policy's declared branch
// to what its descriptor actually builds, so the facts the compiler
// applies are the facts of the objects the provider creates.
func TestPolicyBranchMatchesTheDescriptor(t *testing.T) {
	policies, err := filepath.Glob(filepath.Join("..", "provider-codegen", "policy", "*.json"))
	if err != nil || len(policies) == 0 {
		t.Fatalf("no policies found (%v)", err)
	}
	declared := map[string]bool{}
	for _, path := range policies {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var policy struct {
			Branch map[string]string `json:"branch"`
		}
		if err := json.Unmarshal(raw, &policy); err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		if len(policy.Branch) == 0 {
			continue
		}
		prefix := strings.TrimSuffix(filepath.Base(path), ".json")
		declared[prefix] = true
		build, ok := branchSurfaceObjects[prefix]
		if !ok {
			t.Errorf("%s declares branch %v, but branchSurfaceObjects has no descriptor to check it against", prefix, policy.Branch)
			continue
		}
		encoded, err := json.Marshal(build())
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err := json.Unmarshal(encoded, &wire); err != nil {
			t.Fatal(err)
		}
		for key, want := range policy.Branch {
			if got := fmt.Sprint(wire[key]); got != want {
				t.Errorf("%s: policy branch says %s=%s, but the descriptor creates with %s=%v", prefix, key, want, key, wire[key])
			}
		}
	}
	for prefix := range branchSurfaceObjects {
		if !declared[prefix] {
			t.Errorf("branchSurfaceObjects names %s, whose policy declares no branch; remove the entry", prefix)
		}
	}
}
