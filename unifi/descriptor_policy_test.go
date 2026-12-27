package unifi

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The policy file and the surfaces on the kit must agree in both
// directions: a missing closure doesn't compile, but missing data just
// isn't there, so a check that only asks "does every policy entry name a
// real surface" lets a surface drop out of generation with everything
// green, and one that only asks "does every surface have an entry" lets
// the file accumulate entries for surfaces that no longer exist. Each
// failure names the surface, since "the policy is out of sync" sends the
// next person to read the whole file.

type descriptorPolicy struct {
	Surfaces map[string]struct {
		SDKType       string            `json:"sdk_type"`
		DurationUnits map[string]string `json:"duration_units"`
		SchemaVersion int               `json:"schema_version"`
	} `json:"surfaces"`
}

func loadDescriptorPolicy(t *testing.T) descriptorPolicy {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "provider-codegen", "policy", "resource-decisions.json"))
	if err != nil {
		t.Fatalf("reading the policy: %v", err)
	}
	var policy descriptorPolicy
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatalf("parsing the policy: %v", err)
	}
	if len(policy.Surfaces) == 0 {
		t.Fatal("the policy declares no surfaces, so both directions below would pass vacuously")
	}
	return policy
}

// kitServedSurfaces finds every type in this package that embeds
// resourcekit.Resource, and resolves its Terraform type name from an explicit
// Metadata method or its Spec.TypeName.
func kitServedSurfaces(t *testing.T) map[string]string {
	t.Helper()
	return kitEmbeddingSurfaces(t, "Resource")
}

// kitServedCompositeSurfaces is kitServedSurfaces' counterpart for
// resourcekit.Composite (settingResource, so far the only one). Kept
// separate rather than folded into kitServedSurfaces: three other
// consolidated checks call kitServedSurfaces and assume one Spec/Backend per
// surface (elide, zero-read, and write-path classification), which a
// Composite's per-section Specs don't have -- only the policy cross-check
// below wants every kit-served surface, of either shape, uniformly.
func kitServedCompositeSurfaces(t *testing.T) map[string]string {
	t.Helper()
	return kitEmbeddingSurfaces(t, "Composite")
}

func parseNonTestPackageFiles(t *testing.T) []*ast.File {
	t.Helper()
	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	parsed := make([]*ast.File, 0, len(files))
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", path, err)
		}
		parsed = append(parsed, file)
	}
	return parsed
}

// kitEmbeddingSurfaces finds every type in this package that embeds
// resourcekit.<kitType>, and reads the Terraform type name from an explicit
// Metadata method or from the Spec.TypeName assigned in its constructor.
func kitEmbeddingSurfaces(t *testing.T, kitType string) map[string]string {
	t.Helper()
	embeds := map[string]bool{}
	byStruct := map[string]string{}
	parsed := parseNonTestPackageFiles(t)

	for _, file := range parsed {
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			structure, ok := spec.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range structure.Fields.List {
				if len(field.Names) != 0 {
					continue // embedded fields have no name
				}
				// A two-parameter generic (Resource[M, S]) parses as
				// IndexListExpr; a one-parameter one (Composite[M]) parses
				// as plain IndexExpr instead -- both must be tried.
				var selector *ast.SelectorExpr
				switch index := field.Type.(type) {
				case *ast.IndexListExpr:
					selector, _ = index.X.(*ast.SelectorExpr)
				case *ast.IndexExpr:
					selector, _ = index.X.(*ast.SelectorExpr)
				}
				if selector == nil {
					continue
				}
				pkg, ok := selector.X.(*ast.Ident)
				if ok && pkg.Name == "resourcekit" && selector.Sel.Name == kitType {
					embeds[spec.Name.Name] = true
				}
			}
			return true
		})
	}

	for _, file := range parsed {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "Metadata" || fn.Recv == nil || fn.Body == nil {
				continue
			}
			star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			ident, ok := star.X.(*ast.Ident)
			if !ok || !embeds[ident.Name] {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				assign, ok := n.(*ast.AssignStmt)
				if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
					return true
				}
				sel, ok := assign.Lhs[0].(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "TypeName" {
					return true
				}
				if binary, ok := assign.Rhs[0].(*ast.BinaryExpr); ok {
					if lit, ok := binary.Y.(*ast.BasicLit); ok {
						byStruct[ident.Name] = "unifi" + strings.Trim(lit.Value, `"`)
					}
				}
				return true
			})
		}
	}

	if kitType == "Resource" {
		specTypes := specFuncTypeNames(parsed)
		for structName, typeName := range resourceSpecTypeNames(parsed, embeds, specTypes) {
			if _, ok := byStruct[structName]; !ok {
				byStruct[structName] = "unifi_" + typeName
			}
		}
	}

	names := make(map[string]string, len(byStruct))
	for structName, typeName := range byStruct {
		names[typeName] = structName
	}

	if len(embeds) == 0 {
		t.Fatalf("no type in this package embeds resourcekit.%s; the detector is broken, "+
			"not the tree -- an empty result here would pass both directions below", kitType)
	}
	if len(names) != len(embeds) {
		t.Errorf("%d type(s) embed the kit but %d declare a Metadata TypeName or Spec.TypeName; "+
			"a kit-served surface with neither cannot be matched against its policy entry here",
			len(embeds), len(names))
	}
	return names
}

// specFuncTypeNames maps each function returning a resourcekit.Spec to its
// TypeName literal.
func specFuncTypeNames(parsed []*ast.File) map[string]string {
	out := map[string]string{}
	for _, file := range parsed {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil || !returnsKitSpec(fn.Type.Results) {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok || !isKitSpecExpr(lit.Type) {
					return true
				}
				if name := specLiteralTypeName(lit); name != "" {
					out[fn.Name.Name] = name
					return false
				}
				return true
			})
		}
	}
	return out
}

func resourceSpecTypeNames(
	parsed []*ast.File, embeds map[string]bool, specTypes map[string]string,
) map[string]string {
	out := map[string]string{}
	for _, file := range parsed {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			structName := returnedStructPtr(fn.Type.Results)
			if !embeds[structName] {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				assign, ok := n.(*ast.AssignStmt)
				if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
					return true
				}
				sel, ok := assign.Lhs[0].(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Spec" {
					return true
				}
				switch rhs := assign.Rhs[0].(type) {
				case *ast.CallExpr:
					if callee, ok := rhs.Fun.(*ast.Ident); ok {
						if name, found := specTypes[callee.Name]; found {
							out[structName] = name
						}
					}
				case *ast.CompositeLit:
					if name := specLiteralTypeName(rhs); name != "" {
						out[structName] = name
					}
				}
				return true
			})
		}
	}
	return out
}

func returnsKitSpec(results *ast.FieldList) bool {
	if results == nil || len(results.List) != 1 {
		return false
	}
	return isKitSpecExpr(results.List[0].Type)
}

func isKitSpecExpr(expr ast.Expr) bool {
	idx, ok := expr.(*ast.IndexListExpr)
	if !ok {
		return false
	}
	sel, ok := idx.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "resourcekit" && sel.Sel.Name == "Spec"
}

func specLiteralTypeName(lit *ast.CompositeLit) string {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "TypeName" {
			continue
		}
		bl, ok := kv.Value.(*ast.BasicLit)
		if !ok || bl.Kind != token.STRING {
			continue
		}
		name, err := strconv.Unquote(bl.Value)
		if err == nil {
			return name
		}
	}
	return ""
}

func returnedStructPtr(results *ast.FieldList) string {
	if results == nil || len(results.List) != 1 {
		return ""
	}
	star, ok := results.List[0].Type.(*ast.StarExpr)
	if !ok {
		return ""
	}
	id, ok := star.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return id.Name
}

// allKitServedSurfaces is every surface the policy cross-check below wants
// covered: kitServedSurfaces' Resource-embedding surfaces plus
// kitServedCompositeSurfaces' Composite-embedding ones.
func allKitServedSurfaces(t *testing.T) map[string]string {
	t.Helper()
	all := map[string]string{}
	for name, structName := range kitServedSurfaces(t) {
		all[name] = structName
	}
	for name, structName := range kitServedCompositeSurfaces(t) {
		all[name] = structName
	}
	return all
}

func TestEveryKitSurfaceHasAPolicyEntry(t *testing.T) {
	policy := loadDescriptorPolicy(t)
	served := allKitServedSurfaces(t)

	var missing []string
	for name := range served {
		if _, ok := policy.Surfaces[name]; !ok {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	for _, name := range missing {
		t.Errorf("%s is served by the kit and has no entry in "+
			"provider-codegen/policy/resource-decisions.json", name)
	}
}

func TestEveryPolicyEntryNamesAKitSurface(t *testing.T) {
	policy := loadDescriptorPolicy(t)
	served := allKitServedSurfaces(t)

	var stale []string
	for name := range policy.Surfaces {
		if _, ok := served[name]; !ok {
			stale = append(stale, name)
		}
	}
	sort.Strings(stale)
	for _, name := range stale {
		t.Errorf("the policy carries an entry for %s, which no type in this package serves "+
			"from the kit; an entry for a surface that does not exist describes nothing", name)
	}
}

// TestEveryPolicyEntryDeclaresAnSDKType stops an entry existing but saying
// nothing, which would satisfy both directions above while carrying no decision.
func TestEveryPolicyEntryDeclaresAnSDKType(t *testing.T) {
	policy := loadDescriptorPolicy(t)
	for name, entry := range policy.Surfaces {
		if strings.TrimSpace(entry.SDKType) == "" {
			t.Errorf("%s has a policy entry with no sdk_type, so it decides nothing", name)
		}
	}
}
