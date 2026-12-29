package resourcekit

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// WireNameProblems reports every descriptor field whose Wire disagrees with
// the SDK struct's own json tag. Wire is hand-transcribed from the SDK
// struct and differs from the Terraform name often enough to matter
// (dns_record's name is key, firewall_rule's icmp_v6_typename is
// icmpv6_typename).
//
// A wrong name isn't a compile error: the checks that go by wire name would
// look at another attribute.
//
// This reads the SDK struct directly rather than a mapping file, the same
// mechanism ElideProblems uses on the model side, which keeps it working for
// surfaces with no mapping file.
func WireNameProblems[M any, S any](spec Spec[M, S]) []string {
	var sdk S
	tags := jsonOffsets(&sdk)

	tagValues := make([]string, 0, len(tags))
	for _, tag := range tags {
		tagValues = append(tagValues, tag)
	}

	var problems []string
	for _, field := range spec.Fields {
		if wrapper, ok := field.(interface{ Unwrap() Field[M, S] }); ok {
			field = wrapper.Unwrap()
		}
		field, _ := checked(field)
		// A field naming several attributes is checked by name, not accessor:
		// it has no single SDK function to follow, so each name is verified
		// against the type's tags directly. That proves the name exists, not
		// that the field and name agree -- the whole of what can be known here.
		if multi, ok := any(field).(multiWireField); ok {
			names := multi.wireNames()
			if len(names) == 0 {
				problems = append(problems, fmt.Sprintf(
					"%s: a field mapping several attributes names none, so nothing "+
						"says what it carries", spec.TypeName))
				continue
			}
			for _, name := range names {
				if !slices.Contains(tagValues, name) {
					problems = append(problems, fmt.Sprintf(
						"%s: field %q is not an attribute of the SDK type", spec.TypeName, name))
				}
			}
			continue
		}

		value := reflect.ValueOf(field)
		accessor := value.FieldByName("SDK")
		if !accessor.IsValid() || accessor.Kind() != reflect.Func {
			problems = append(problems, fmt.Sprintf(
				"%s: field %q has no SDK accessor the check could follow, so its wire name is unverifiable",
				spec.TypeName,
				field.WireName(),
			))
			continue
		}
		results := accessor.Call([]reflect.Value{reflect.ValueOf(&sdk)})
		if len(results) != 1 || results[0].Kind() != reflect.Ptr {
			problems = append(problems, fmt.Sprintf(
				"%s: field %q has an SDK accessor returning %s rather than a pointer",
				spec.TypeName, field.WireName(), results[0].Kind()))
			continue
		}
		tag, ok := tags[results[0].Pointer()]
		if !ok {
			problems = append(problems, fmt.Sprintf(
				"%s: field %q reaches a struct field carrying no json tag, so nothing names it on the wire",
				spec.TypeName,
				field.WireName(),
			))
			continue
		}
		if tag != field.WireName() {
			problems = append(problems, fmt.Sprintf(
				"%s: field %q is %q on the wire",
				spec.TypeName, field.WireName(), tag))
		}
	}
	sort.Strings(problems)
	return problems
}

// jsonOffsets maps each SDK struct field's address to its json name.
//
// An embedded struct's fields count as the outer one's, as in the encoding.
// Unexported ones are skipped: a descriptor cannot reach them.
func jsonOffsets(sdk any) map[uintptr]string {
	out := map[uintptr]string{}
	value := reflect.ValueOf(sdk).Elem()
	typ := value.Type()
	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" && field.Anonymous && field.Type.Kind() == reflect.Struct {
			maps.Copy(out, jsonOffsets(value.Field(i).Addr().Interface()))
		}
		if tag == "" || tag == "-" {
			continue
		}
		if comma := strings.IndexByte(tag, ','); comma >= 0 {
			tag = tag[:comma]
		}
		if tag == "" {
			continue
		}
		out[value.Field(i).Addr().Pointer()] = tag
	}
	return out
}
