package resourcekit

import (
	"context"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// eachAttribute replaces every attribute of into with merge of the same
// attribute of from and into.
func eachAttribute[M any](from, into *M, merge func(from, into attr.Value) attr.Value) {
	source, target := reflect.ValueOf(from).Elem(), reflect.ValueOf(into).Elem()
	for i := range target.NumField() {
		if !target.Field(i).CanSet() {
			continue
		}
		was, ok := source.Field(i).Interface().(attr.Value)
		now, ok2 := target.Field(i).Interface().(attr.Value)
		if !ok || !ok2 {
			continue
		}
		if merged := reflect.ValueOf(merge(was, now)); merged.Type() == target.Field(i).Type() {
			target.Field(i).Set(merged)
		}
	}
}

// fillUnknown is planned with every unknown replaced by the prior value.
// A list's elements line up only when neither side changed its length.
func fillUnknown(prior, planned attr.Value) attr.Value {
	if planned.IsUnknown() {
		return prior
	}
	if planned.IsNull() || prior.IsNull() || prior.IsUnknown() {
		return planned
	}
	switch planned := planned.(type) {
	case types.Object:
		if prior, ok := prior.(types.Object); ok {
			return mergeObject(prior, planned, fillUnknown)
		}
	case types.List:
		if prior, ok := prior.(types.List); ok {
			return mergeList(prior, planned, fillUnknown)
		}
	}
	return planned
}

// fillPlanned is the plan with each unknown replaced by the prior value. The
// elements of a list named in ElementKeys are paired by those members, so a
// computed value stays with its element when the list is changed.
func (s Spec[M, S]) fillPlanned(plan, prior *M) M {
	next, paired := *plan, *prior
	was, now := reflect.ValueOf(&paired).Elem(), reflect.ValueOf(plan).Elem()
	for i := range was.NumField() {
		keys := s.ElementKeys[was.Type().Field(i).Tag.Get("tfsdk")]
		if len(keys) == 0 {
			continue
		}
		before, ok := was.Field(i).Interface().(types.List)
		after, ok2 := now.Field(i).Interface().(types.List)
		if ok && ok2 && !before.IsNull() && !after.IsNull() && !after.IsUnknown() {
			was.Field(i).Set(reflect.ValueOf(pairElements(before, after, keys)))
		}
	}
	eachAttribute(&paired, &next, fillUnknown)
	return next
}

// pairElements puts each prior element at the index of the planned one with
// the same keys, and a null where there is none or more than one. An element
// whose keys are still unknown keeps its place.
func pairElements(prior, planned types.List, keys []string) types.List {
	was, now := prior.Elements(), planned.Elements()
	places := map[string][]int{}
	for i, element := range was {
		id, _ := elementIdentity(element, keys)
		places[id] = append(places[id], i)
	}
	count := map[string]int{}
	for _, element := range now {
		id, _ := elementIdentity(element, keys)
		count[id]++
	}
	object, ok := prior.ElementType(context.Background()).(types.ObjectType)
	if !ok {
		return prior
	}
	paired := make([]attr.Value, len(now))
	for i, element := range now {
		paired[i] = types.ObjectNull(object.AttrTypes)
		id, known := elementIdentity(element, keys)
		switch {
		case !known && len(was) == len(now):
			paired[i] = was[i]
		case known && id != "" && len(places[id]) == 1 && count[id] == 1:
			paired[i] = was[places[id][0]]
		}
	}
	return types.ListValueMust(object, paired)
}

// elementIdentity renders an element's keys, or "" when it has none. known is
// false while the controller still has to decide one.
func elementIdentity(element attr.Value, keys []string) (id string, known bool) {
	object, ok := element.(types.Object)
	if !ok {
		return "", true
	}
	members := object.Attributes()
	parts := make([]string, len(keys))
	for i, key := range keys {
		if members[key].IsUnknown() {
			return "", false
		}
		parts[i] = members[key].String()
	}
	if members[keys[0]].IsNull() {
		return "", true
	}
	return strings.Join(parts, "\x00"), true
}

// reconcile is what state should hold for an attribute known before and
// answered now. The answer wins, except that a zero and an absence are one
// thing, and so are two spellings of one value: there the known form stands,
// or it would show as a change nobody made.
func reconcile(ctx context.Context) func(known, answer attr.Value) attr.Value {
	return func(known, answer attr.Value) attr.Value { return reconcileValue(ctx, known, answer, false) }
}

func reconcileValue(ctx context.Context, known, answer attr.Value, nested bool) attr.Value {
	if known.IsUnknown() || answer.IsUnknown() || known.Equal(answer) {
		return answer
	}
	if known.IsNull() {
		// Only inside an object: at the top level the field's own Elide says
		// what an empty answer means.
		if nested && IsZero(ctx, answer) {
			return known
		}
		return answer
	}
	if answer.IsNull() {
		if IsZero(ctx, known) {
			return known
		}
		return answer
	}
	inner := func(known, answer attr.Value) attr.Value { return reconcileValue(ctx, known, answer, true) }
	switch answer := answer.(type) {
	case types.Object:
		if known, ok := known.(types.Object); ok {
			return mergeObject(known, answer, inner)
		}
	case types.List:
		if known, ok := known.(types.List); ok {
			return mergeList(known, answer, inner)
		}
	case types.Set:
		if known, ok := known.(types.Set); ok && sameMembers(known.Elements(), answer.Elements(), inner) {
			return known
		}
	case basetypes.StringValuable:
		semantic, ok := known.(basetypes.StringValuableWithSemanticEquals)
		if !ok {
			break
		}
		if same, diags := semantic.StringSemanticEquals(ctx, answer); same && !diags.HasError() {
			return known
		}
	}
	return answer
}

// IsZero reports the values a controller also expresses by leaving a key out.
func IsZero(ctx context.Context, value attr.Value) bool {
	switch value := value.(type) {
	case types.Bool:
		return !value.ValueBool()
	case types.Int64:
		return value.ValueInt64() == 0
	case types.Float64:
		return value.ValueFloat64() == 0
	case types.List:
		return len(value.Elements()) == 0
	case types.Set:
		return len(value.Elements()) == 0
	case timetypes.GoDuration:
		length, diags := value.ValueGoDuration()
		return !diags.HasError() && length == 0
	case basetypes.StringValuable:
		text, diags := value.ToStringValue(ctx)
		return !diags.HasError() && text.ValueString() == ""
	}
	return false
}

func mergeObject(from, into types.Object, merge func(from, into attr.Value) attr.Value) attr.Value {
	was, merged := from.Attributes(), into.Attributes()
	for name, value := range merged {
		if before, ok := was[name]; ok {
			merged[name] = merge(before, value)
		}
	}
	object, diags := types.ObjectValue(into.AttributeTypes(context.Background()), merged)
	if diags.HasError() {
		return into
	}
	return object
}

func mergeList(from, into types.List, merge func(from, into attr.Value) attr.Value) attr.Value {
	was, merged := from.Elements(), into.Elements()
	if len(was) != len(merged) {
		return into
	}
	for i, value := range merged {
		merged[i] = merge(was[i], value)
	}
	list, diags := types.ListValue(into.ElementType(context.Background()), merged)
	if diags.HasError() {
		return into
	}
	return list
}

// sameMembers pairs each answered member with a known one it reconciles to.
func sameMembers(known, answer []attr.Value, reconcile func(known, answer attr.Value) attr.Value) bool {
	if len(known) != len(answer) {
		return false
	}
	taken := make([]bool, len(known))
next:
	for _, value := range answer {
		for i, candidate := range known {
			if !taken[i] && reconcile(candidate, value).Equal(candidate) {
				taken[i] = true
				continue next
			}
		}
		return false
	}
	return true
}

// Unmet lists where state differs from a value plan promised, the comparison
// Terraform core makes after an apply. A set differs as a whole.
func Unmet(plan, state tftypes.Value) []*tftypes.AttributePath {
	return unmet(tftypes.NewAttributePath(), plan, state)
}

func unmet(at *tftypes.AttributePath, plan, state tftypes.Value) []*tftypes.AttributePath {
	differs := []*tftypes.AttributePath{at}
	if !plan.IsKnown() || plan.IsNull() && state.IsNull() {
		return nil
	}
	if plan.IsNull() || state.IsNull() || !state.IsKnown() {
		return differs
	}
	var out []*tftypes.AttributePath
	switch {
	case plan.Type().Is(tftypes.Object{}), plan.Type().Is(tftypes.Map{}):
		var want, got map[string]tftypes.Value
		if plan.As(&want) != nil || state.As(&got) != nil || len(want) != len(got) {
			return differs
		}
		for name, value := range want {
			step := at.WithAttributeName(name)
			if plan.Type().Is(tftypes.Map{}) {
				step = at.WithElementKeyString(name)
			}
			out = append(out, unmet(step, value, got[name])...)
		}
		return out
	case plan.Type().Is(tftypes.List{}), plan.Type().Is(tftypes.Tuple{}):
		var want, got []tftypes.Value
		if plan.As(&want) != nil || state.As(&got) != nil || len(want) != len(got) {
			return differs
		}
		for i := range want {
			out = append(out, unmet(at.WithElementKeyInt(i), want[i], got[i])...)
		}
		return out
	case plan.Type().Is(tftypes.Set{}):
		var want, got []tftypes.Value
		if plan.As(&want) != nil || state.As(&got) != nil || len(want) != len(got) {
			return differs
		}
	member:
		for _, value := range want {
			for i, candidate := range got {
				if len(unmet(at, value, candidate)) == 0 {
					got = append(append([]tftypes.Value{}, got[:i]...), got[i+1:]...)
					continue member
				}
			}
			return differs
		}
		return nil
	default:
		if plan.Equal(state) {
			return nil
		}
		return differs
	}
}
