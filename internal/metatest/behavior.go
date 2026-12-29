package metatest

import (
	"slices"
	"strings"

	"oddparts.dev/go-unifi/meta"
)

// Release is what one controller release was measured to do. Every map is
// keyed by type name, and a field by its dotted wire path with array elements
// marked "[]" ("areas[].network_ids").
type Release struct {
	Name string

	RequiredOnCreate     map[string][]string
	RequiredOnCreateWhen map[string]map[string][]string
	AbsentWhenUnset      map[string][]string
	ReadOnly             map[string][]string
	NotServed            map[string]string

	Ranges map[string]map[string]meta.Range
	Enums  map[string]map[string]meta.Enum
	// ValueTried holds the fields whose reply was recorded per kind of value.
	ValueTried map[string][]string
}

// ByRelease splits meta's measurements by release, oldest first.
func ByRelease() []Release {
	out := make([]Release, 0, len(meta.ReleaseNames))
	for _, name := range meta.ReleaseNames {
		release := Release{
			Name:                 name,
			RequiredOnCreate:     map[string][]string{},
			RequiredOnCreateWhen: map[string]map[string][]string{},
			AbsentWhenUnset:      map[string][]string{},
			ReadOnly:             map[string][]string{},
			NotServed:            map[string]string{},
			Ranges:               map[string]map[string]meta.Range{},
			Enums:                map[string]map[string]meta.Enum{},
			ValueTried:           map[string][]string{},
		}
		for _, r := range meta.Resources {
			for _, m := range r.Measured {
				if !m.Releases.Has(name) {
					continue
				}
				if m.NotServed != "" {
					release.NotServed[r.Name] = m.NotServed
				}
				for _, requirement := range m.CreateRequiredWhen {
					put(release.RequiredOnCreateWhen, r.Name, requirement.When, requirement.Fields)
				}
			}
			release.addFields(r.Name, "", r.Fields)
		}
		out = append(out, release)
	}
	return out
}

func (release *Release) addFields(typeName, prefix string, fields []meta.FieldMeta) {
	for _, f := range fields {
		path := prefix + f.Wire
		for _, m := range f.Measured {
			if !m.Releases.Has(release.Name) {
				continue
			}
			list := func(table map[string][]string, holds bool) {
				if holds && !slices.Contains(table[typeName], path) {
					table[typeName] = append(table[typeName], path)
				}
			}
			list(release.RequiredOnCreate, m.RequiredOnCreate)
			list(release.AbsentWhenUnset, m.AbsentWhenUnset)
			list(release.ReadOnly, m.ReadOnly)
			list(release.ValueTried, m.ValueTried)
			if m.Range != nil {
				put(release.Ranges, typeName, path, *m.Range)
			}
			if m.Enum != nil {
				put(release.Enums, typeName, path, *m.Enum)
			}
		}
		if strings.HasPrefix(f.Type, "array<") {
			path += "[]"
		}
		release.addFields(typeName, path+".", f.Fields)
	}
}

func put[V any](table map[string]map[string]V, typeName, key string, value V) {
	if table[typeName] == nil {
		table[typeName] = map[string]V{}
	}
	table[typeName][key] = value
}
