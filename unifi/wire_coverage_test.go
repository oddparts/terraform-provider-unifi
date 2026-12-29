package unifi

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// wireScenario is one recorded sequence of applies.
type wireScenario struct {
	steps []wireStep
	// unsettled is requireWireExcept's list of steps known not to settle.
	unsettled map[string]string
}

// runWireScenarios records each scenario, named after its testdata/wire file,
// on a controller and a resource of its own.
func runWireScenarios(
	t *testing.T, typeName string, collections func() []*wireCollection, scenarios map[string]wireScenario,
) {
	t.Helper()
	for name, scenario := range scenarios {
		t.Run(name, func(t *testing.T) {
			c := newWireController(t, collections()...)
			r := newWireResource(t, c.url, typeName)
			requireWireExcept(t, name, c, r, scenario.steps, scenario.unsettled)
		})
	}
}

// requireWireCoverage fails for every configurable attribute that no step
// sets, and for every zero (false, 0, "", []) that no step sends although the
// provider accepts it. except names a path, or a path followed by the zero as
// in `lease=0`, with the reason it is not recorded.
func requireWireCoverage(t *testing.T, typeName string, except map[string]string, scenarios map[string]wireScenario) {
	t.Helper()
	r := newWireResource(t, newWireController(t).url, typeName)
	leaves := map[string]tftypes.Type{}
	wireLeaves(r.schema.Block, "", leaves)
	set := map[string]map[string]any{} // path to the first configuration that sets it
	zeroed := map[string]bool{}
	var configs []map[string]any
	for _, name := range slices.Sorted(maps.Keys(scenarios)) {
		for _, step := range scenarios[name].steps {
			configs = append(configs, step.config)
			for path := range leaves {
				for _, value := range wireValues(step.config, strings.Split(path, ".")) {
					if wireIsZero(value) {
						zeroed[path] = true
					} else if set[path] == nil {
						set[path] = step.config
					}
				}
			}
		}
	}
	used := map[string]bool{}
	excepted := func(name string) bool {
		used[name] = except[name] != ""
		return used[name]
	}
	for _, path := range slices.Sorted(maps.Keys(leaves)) {
		if set[path] == nil {
			if !excepted(path) {
				t.Errorf("no step sets %s", path)
			}
			continue
		}
		zero, shown := wireZeroOf(leaves[path])
		if zeroed[path] || zero == nil || !acceptsAnywhere(t, r, configs, path, zero) || excepted(path+shown) {
			continue
		}
		t.Errorf("no step sends %s%s, which the schema accepts", path, shown)
	}
	for name := range except {
		if !used[name] {
			t.Errorf("the exception for %s excuses nothing", name)
		}
	}
}

// wireLeaves collects the configurable attributes that hold no others, and the
// lists and sets that do.
func wireLeaves(block *tfprotov6.SchemaBlock, prefix string, out map[string]tftypes.Type) {
	var walk func(prefix string, attributes []*tfprotov6.SchemaAttribute)
	walk = func(prefix string, attributes []*tfprotov6.SchemaAttribute) {
		for _, a := range attributes {
			switch {
			case !a.Required && !a.Optional, a.Name == "timeouts" && prefix == "":
			case a.NestedType != nil:
				if a.NestedType.Nesting != tfprotov6.SchemaObjectNestingModeSingle {
					out[prefix+a.Name] = tftypes.List{}
				}
				walk(prefix+a.Name+".", a.NestedType.Attributes)
			default:
				out[prefix+a.Name] = a.Type
			}
		}
	}
	walk(prefix, block.Attributes)
	for _, nested := range block.BlockTypes {
		if prefix+nested.TypeName != "timeouts" {
			wireLeaves(nested.Block, prefix+nested.TypeName+".", out)
		}
	}
}

// wireValues returns every non-null value a configuration holds at a path.
func wireValues(config any, path []string) []any {
	switch holder := config.(type) {
	case []any:
		var out []any
		for _, element := range holder {
			out = append(out, wireValues(element, path)...)
		}
		return out
	case map[string]any:
		value, ok := holder[path[0]]
		if !ok || value == nil {
			return nil
		}
		if len(path) == 1 {
			return []any{value}
		}
		return wireValues(value, path[1:])
	}
	return nil
}

func wireIsZero(value any) bool {
	list, isList := value.([]any)
	return value == false || value == 0 || value == "" || (isList && len(list) == 0)
}

func wireZeroOf(typ tftypes.Type) (zero any, shown string) {
	switch {
	case typ.Is(tftypes.Bool):
		return false, "=false"
	case typ.Is(tftypes.Number):
		return 0, "=0"
	case typ.Is(tftypes.String):
		return "", `=""`
	case typ.Is(tftypes.List{}), typ.Is(tftypes.Set{}):
		return []any{}, "=[]"
	}
	return nil, ""
}

// acceptsAnywhere reports whether validation takes the value at path in any
// configuration that sets it.
func acceptsAnywhere(t *testing.T, r *wireResource, configs []map[string]any, path string, value any) bool {
	t.Helper()
	for _, config := range configs {
		changed, ok := wireReplace(config, strings.Split(path, "."), value)
		zeroed, isObject := changed.(map[string]any)
		if !ok || !isObject {
			continue
		}
		resp, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: r.typeName, Config: dynamicValue(t, r.typ, r.config(t, zeroed)),
			ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
		})
		if err != nil {
			t.Fatalf("ValidateResourceConfig: %v", err)
		}
		if !slices.ContainsFunc(resp.Diagnostics, func(d *tfprotov6.Diagnostic) bool {
			return d.Severity == tfprotov6.DiagnosticSeverityError
		}) {
			return true
		}
	}
	return false
}

// wireReplace copies a configuration with the first value set at path replaced.
func wireReplace(config any, path []string, value any) (any, bool) {
	switch holder := config.(type) {
	case []any:
		for i, element := range holder {
			if changed, ok := wireReplace(element, path, value); ok {
				out := slices.Clone(holder)
				out[i] = changed
				return out, true
			}
		}
	case map[string]any:
		was, ok := holder[path[0]]
		if !ok || was == nil {
			return nil, false
		}
		if len(path) > 1 {
			if value, ok = wireReplace(was, path[1:], value); !ok {
				return nil, false
			}
		}
		return merged(holder, map[string]any{path[0]: value}), true
	}
	return nil, false
}
