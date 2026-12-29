// Package metatest indexes go-unifi's meta package for tests.
package metatest

import "oddparts.dev/go-unifi/meta"

// Constraints returns the controller's validation rules for the types of pkg
// ("unifi" or "unifi/settings"), by type name and wire. A settings section goes
// by the controller's name for it, such as "SettingRadius".
func Constraints(pkg string) map[string]map[string]meta.Constraint {
	out := map[string]map[string]meta.Constraint{}
	var add func(name string, fields []meta.FieldMeta)
	add = func(name string, fields []meta.FieldMeta) {
		for _, f := range fields {
			if f.Constraint != nil {
				if out[name] == nil {
					out[name] = map[string]meta.Constraint{}
				}
				out[name][f.Wire] = *f.Constraint
			}
			if f.Struct != "" {
				add(f.Struct, f.Fields)
			}
		}
	}
	for _, r := range meta.Resources {
		if r.Package == pkg {
			add(r.Name, r.Fields)
		}
	}
	return out
}
