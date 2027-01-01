package resourcekit

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// NestedAttrTypes returns the attribute types of the nested attribute or block
// at path inside built, unwrapping list, set, and map containers along the way.
func NestedAttrTypes(built schema.Schema, path ...string) map[string]attr.Type {
	if len(path) == 0 {
		panic("resourcekit.NestedAttrTypes: empty path")
	}
	var t attr.Type
	if a, ok := built.Attributes[path[0]]; ok {
		t = a.GetType()
	} else if b, ok := built.Blocks[path[0]]; ok {
		t = b.Type()
	} else {
		panic(fmt.Sprintf("resourcekit.NestedAttrTypes(%q): %q not found in schema", strings.Join(path, "."), path[0]))
	}
	for _, step := range path[1:] {
		members, ok := unwrapAttrTypes(t)
		if !ok {
			panic(fmt.Sprintf("resourcekit.NestedAttrTypes(%q): cannot descend into %T", strings.Join(path, "."), t))
		}
		next, ok := members[step]
		if !ok {
			panic(fmt.Sprintf("resourcekit.NestedAttrTypes(%q): %q not found", strings.Join(path, "."), step))
		}
		t = next
	}
	members, ok := unwrapAttrTypes(t)
	if !ok {
		panic(fmt.Sprintf("resourcekit.NestedAttrTypes(%q): leaf %T has no attributes", strings.Join(path, "."), t))
	}
	return members
}

func unwrapAttrTypes(t attr.Type) (map[string]attr.Type, bool) {
	for {
		if elem, ok := t.(attr.TypeWithElementType); ok {
			t = elem.ElementType()
			continue
		}
		if obj, ok := t.(attr.TypeWithAttributeTypes); ok {
			return obj.AttributeTypes(), true
		}
		return nil, false
	}
}
