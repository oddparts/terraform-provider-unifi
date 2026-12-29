package unifi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// fullProbeObject populates every member of an object type, through the type
// itself so a string-valuable custom type gets a value that fits.
func fullProbeObject(t *testing.T, attrTypes map[string]attr.Type) types.Object {
	t.Helper()
	values := make(map[string]attr.Value, len(attrTypes))
	for name, attrType := range attrTypes {
		values[name] = populatedAttr(t, attrType)
	}
	object, diags := types.ObjectValue(attrTypes, values)
	if diags.HasError() {
		t.Fatalf("building the full probe object: %v", diags)
	}
	return object
}

// descriptorsDeclaringScatteredObjectField globs every *_descriptor.go file
// and returns the base names of the ones declaring at least one
// ScatteredObjectField literal, so a walk built from a hand-picked list of
// surfaces has something to check itself against.
func descriptorsDeclaringScatteredObjectField(t *testing.T) []string {
	t.Helper()
	descriptors, err := filepath.Glob(filepath.Join("..", "unifi", "*_descriptor.go"))
	if err != nil {
		t.Fatal(err)
	}
	if len(descriptors) == 0 {
		t.Fatal("no descriptor files found; the glob is wrong and this asserts nothing")
	}
	var have []string
	for _, path := range descriptors {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", path, err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok && isScatteredObjectField(lit) {
				found = true
			}
			return true
		})
		if found {
			have = append(have, filepath.Base(path))
		}
	}
	sort.Strings(have)
	return have
}

// TestNoSurfaceMasksAZeroForAPartlyFilledBlock walks the surfaces whose
// descriptors carry a scattered object. A partly filled block (e.g.
// wan { port = "8080" }) is set, so every wire it spans joins the mask --
// including ones whose members are null and whose zero then overwrites
// whatever the controller holds.
//
// A surface whose members can't take a generated value fails here rather
// than going unmeasured.
//
// The walk below is a hand-picked list of surfaces, checked against
// the descriptor files themselves before walking anything, so a new
// ScatteredObjectField fails here rather than shipping unmeasured.
func TestNoSurfaceMasksAZeroForAPartlyFilledBlock(t *testing.T) {
	wantScattered := []string{
		"network_descriptor.go",
	}
	haveScattered := descriptorsDeclaringScatteredObjectField(t)
	mismatch := len(haveScattered) != len(wantScattered)
	if !mismatch {
		for i, name := range haveScattered {
			if name != wantScattered[i] {
				mismatch = true
				break
			}
		}
	}
	if mismatch {
		t.Fatalf("descriptor files declaring a ScatteredObjectField = %v, want %v; the walk "+
			"below is a hand-picked list built to match this set exactly, and a mismatch "+
			"means a surface is either walked here without still declaring one, or declares "+
			"one without being walked", haveScattered, wantScattered)
	}

	var unmeasured []string
	note := func(surface string, err error) {
		unmeasured = append(unmeasured, surface)
		t.Logf("%s: not measured -- %v", surface, err)
	}
	// network's always-assigned wires are pinned in
	// TestNetworkNarrowingStaysSafeWhileWiresAreUnclassified, not here, so
	// failing on them in both places wouldn't catch either going stale.
	// Every other surface must have none.
	alwaysAssigned := map[string]int{}

	for _, field := range scatteredFieldsOf(t, networkKitSpec()) {
		report, err := resourcekit.MaskedZeroProblems(t.Context(), field,
			fullProbeObject(t, field.AttrTypes), func(n *ui.Network) {
				n.Purpose = ui.PurposeCorporate
				subnet := "10.0.0.0/24"
				n.IPSubnet = &subnet
			})
		if err != nil {
			note("network/"+field.Wires[0], err)
			continue
		}
		for _, problem := range report.Guarded {
			t.Errorf("network: %s", problem)
		}
		alwaysAssigned["network"] += len(report.AlwaysAssigned)
	}

	// network's own pin is the other half of this check, and it has to be
	// non-empty or the two have drifted apart.
	if alwaysAssigned["network"] == 0 {
		t.Error("network reports no always-assigned wires here, but " +
			"TestNetworkNarrowingStaysSafeWhileWiresAreUnclassified pins twenty-three " +
			"of them; one of the two instruments has stopped seeing its subject")
	}

	if len(unmeasured) != 0 {
		t.Errorf("unmeasured = %v, want none", unmeasured)
	}
}

// withoutProbeMember nulls one member of an object and leaves the rest.
func withoutProbeMember(t *testing.T, full types.Object, unset string) types.Object {
	t.Helper()
	attrTypes := full.AttributeTypes(t.Context())
	values := make(map[string]attr.Value, len(attrTypes))
	for name, value := range full.Attributes() {
		values[name] = value
	}
	values[unset] = nullAttr(attrTypes[unset])
	object, diags := types.ObjectValue(attrTypes, values)
	if diags.HasError() {
		t.Fatalf("building a probe object without %q: %v", unset, diags)
	}
	return object
}
