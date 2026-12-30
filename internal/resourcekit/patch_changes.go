package resourcekit

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	ui "oddparts.dev/go-unifi/unifi"
)

// changes is the patch an update sends: the members this change moves, and what
// goes with them. A member that the plan and the prior state write alike stays
// out, or it would undo whatever the controller was told since the refresh.
func (b PatchBackend[M, S, P]) changes(
	ctx context.Context, fields []Field[M, S], c Change[M],
) (p *P, changed bool, diags diag.Diagnostics) {
	p, diags = b.patch(ctx, fields, c)
	if c.Prior == nil || diags.HasError() {
		return p, true, diags
	}
	// A member that the prior state could not write is missing here, so it is sent.
	before, _ := b.patch(withoutValues{ctx}, fields,
		Change[M]{Config: c.Prior, Plan: c.Prior, Prior: c.Prior, Next: c.Prior, Prefetched: c.Prefetched})
	planned := *p
	for _, field := range fields {
		if nested, ok := field.(narrower[P]); ok {
			nested.narrow(p, before)
		}
	}
	now, was, all := patchMembers(p), patchMembers(before), patchMembers(&planned)
	for i, member := range now {
		switch {
		case member.optional && member.value.IsZero(): // removed, with nothing to clear it by
		case !sameMember(member.value, was[i].value):
			changed = true
		case member.optional:
			member.value.SetZero()
		}
	}
	restore := func(names []string) {
		for i, member := range now {
			if member.optional && slices.Contains(names, member.wire) {
				member.value.Set(all[i].value)
			}
		}
	}
	for _, group := range b.Together {
		if slices.ContainsFunc(now, func(m patchMember) bool {
			return !m.value.IsZero() && slices.Contains(group, m.wire)
		}) {
			restore(group)
		}
	}
	if changed {
		restore(b.Always)
	}
	return p, changed, diags
}

// withoutValues hides what a resource keeps in its context for one write from
// a patch that is only compared.
type withoutValues struct{ context.Context }

func (withoutValues) Value(any) any { return nil }

// patchMember is one member of a patch. An optional one can be left out.
type patchMember struct {
	wire     string
	optional bool
	value    reflect.Value
}

// patchMembers lists the exported members of a patch, embedded ones included.
func patchMembers(patch any) []patchMember {
	var members []patchMember
	value := reflect.ValueOf(patch).Elem()
	for i := range value.NumField() {
		field := value.Type().Field(i)
		tag := field.Tag.Get("json")
		switch {
		case !field.IsExported():
		case field.Anonymous && tag == "":
			members = append(members, patchMembers(value.Field(i).Addr().Interface())...)
		default:
			name, options, _ := strings.Cut(tag, ",")
			members = append(members, patchMember{name, strings.HasPrefix(options, "omit"), value.Field(i)})
		}
	}
	return members
}

// sameMember compares two members as they go on the wire, where a nil list and
// an empty one are the same.
func sameMember(a, b reflect.Value) bool {
	if reflect.DeepEqual(a.Interface(), b.Interface()) {
		return true
	}
	now, err := json.Marshal(a.Interface())
	was, err2 := json.Marshal(b.Interface())
	return isOpt(a.Type()) && !a.IsZero() && !b.IsZero() && err == nil && err2 == nil && bytes.Equal(now, was)
}

// narrower is a field whose member is itself a patch.
type narrower[P any] interface{ narrow(p, before *P) }

// narrow leaves the members of a nested patch that did not change out of it.
// Only an endpoint that merges nested objects has such a member.
func (f patched[M, S, P, T, O]) narrow(p, before *P) {
	if f.nested != nil {
		f.nested(f.to(p), f.to(before))
	}
}

func (f extended[M, S, P]) narrow(p, before *P) {
	if nested, ok := f.PatchField.(narrower[P]); ok {
		nested.narrow(p, before)
	}
}

func narrowOpt[W any](to, before *ui.Opt[W]) {
	now, ok := to.Get()
	was, held := before.Get()
	if !ok || !held || reflect.TypeFor[W]().Kind() != reflect.Struct {
		return
	}
	members, old := patchMembers(&now), patchMembers(&was)
	// A plain struct is replaced whole; a patch has nothing but optional patch members.
	if slices.ContainsFunc(members, func(m patchMember) bool { return !m.optional || !isOpt(m.value.Type()) }) {
		return
	}
	changed := false
	for i, member := range members {
		if sameMember(member.value, old[i].value) {
			member.value.SetZero()
			continue
		}
		changed = true
	}
	if changed {
		*to = ui.Set(now)
	}
}

// isOpt recognises ui.Opt and ui.OptSlice.
func isOpt(typ reflect.Type) bool {
	_, get := typ.MethodByName("Get")
	_, isZero := typ.MethodByName("IsZero")
	return typ.Kind() == reflect.Struct && get && isZero
}
