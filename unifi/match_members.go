package unifi

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// checkMatchMembers holds a traffic match to its kind. byKind names the
// members each kind uses: exactly one of its own must be set, and none of
// another kind's.
func checkMatchMembers(
	at path.Path, match types.Object, kindName string, byKind map[string][]string, diags *diag.Diagnostics,
) {
	members := match.Attributes()
	kind, ok := members[kindName].(types.String)
	if !ok || kind.IsNull() || kind.IsUnknown() {
		return
	}
	own := byKind[kind.ValueString()]
	if len(own) > 0 {
		set, unknown := 0, false
		for _, name := range own {
			unknown = unknown || members[name].IsUnknown()
			if isSet(members[name]) {
				set++
			}
		}
		if set > 1 || set == 0 && !unknown {
			diags.AddAttributeError(at, "Wrong Attributes For "+kindName, fmt.Sprintf(
				"%s %s needs exactly one of: %s.", kindName, kind.ValueString(), strings.Join(own, ", ")))
		}
	}
	for other, names := range byKind {
		for _, name := range names {
			if isSet(members[name]) && !slices.Contains(own, name) {
				diags.AddAttributeError(at.AtName(name), "Wrong Attributes For "+kindName, fmt.Sprintf(
					"%s is only used when %s is %s.", name, kindName, other))
			}
		}
	}
}

func isSet(value attr.Value) bool { return value != nil && !value.IsNull() && !value.IsUnknown() }
