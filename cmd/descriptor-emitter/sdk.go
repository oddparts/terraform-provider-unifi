package main

import (
	"reflect"

	"oddparts.dev/go-unifi/meta"
	ui "oddparts.dev/go-unifi/unifi"
)

// sdkMembers returns the fields of goType in pkg ("unifi" or
// "unifi/settings"), keyed by wire name.
func sdkMembers(pkg, goType string) (map[string]meta.FieldMeta, bool) {
	fields, ok := meta.Lookup(pkg, goType)
	members := make(map[string]meta.FieldMeta, len(fields))
	for _, field := range fields {
		// Empty for a wire only the controller has.
		if field.GoName != "" {
			members[field.Wire] = field
		}
	}
	return members, ok
}

// clientReturns reports whether the SDK client has the method and whether it
// returns goType, a pointer to it or a list of it.
func clientReturns(method, goType string) (exists, returns bool) {
	m, ok := reflect.TypeFor[*ui.ApiClient]().MethodByName(method)
	if !ok {
		return false, false
	}
	for i := range m.Type.NumOut() {
		out := m.Type.Out(i)
		for out.Kind() == reflect.Pointer || out.Kind() == reflect.Slice {
			out = out.Elem()
		}
		if out.Kind() == reflect.Struct && out.Name() == goType {
			return true, true
		}
	}
	return true, false
}
