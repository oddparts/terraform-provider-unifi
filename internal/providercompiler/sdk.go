package providercompiler

import (
	"fmt"

	"oddparts.dev/go-unifi/meta"
)

// SDK is what go-unifi publishes about its types, indexed for compiling.
type SDK struct {
	// structs is every wire type by package and Go type ("unifi.Network"),
	// nested types included.
	structs map[string]meta.ResourceMeta
	// wires is the top-level wires each type models, by the type's SDK name.
	wires    map[string]map[string]bool
	releases []behaviorRelease
}

// projection is the SDK structs one surface serves. The surface's identity
// and collection follow the lead.
type projection struct {
	Lead       meta.ResourceMeta
	Companions []meta.ResourceMeta
}

// LoadSDK indexes the facts of the go-unifi this was built against.
func LoadSDK() (*SDK, error) { return newSDK(meta.ReleaseNames, meta.Resources) }

func newSDK(releases []string, resources []meta.ResourceMeta) (*SDK, error) {
	sdk := &SDK{structs: map[string]meta.ResourceMeta{}, wires: map[string]map[string]bool{}}
	var all []meta.ResourceMeta
	add := func(r meta.ResourceMeta) {
		key := r.Package + "." + r.GoType
		if _, seen := sdk.structs[key]; seen {
			return
		}
		all = append(all, r)
		r.Fields = modelledFields(r.Fields)
		sdk.structs[key] = r
		wires := map[string]bool{}
		for _, field := range r.Fields {
			wires[field.Wire] = true
		}
		sdk.wires[r.Name] = wires
	}
	var addNested func(r meta.ResourceMeta, fields []meta.FieldMeta)
	addNested = func(r meta.ResourceMeta, fields []meta.FieldMeta) {
		for _, field := range fields {
			if field.Struct != "" {
				add(meta.ResourceMeta{
					Package: r.Package, GoType: field.Struct, Name: field.Struct,
					Collection: r.Collection, Branches: r.Branches, Fields: field.Fields,
				})
			}
			addNested(r, field.Fields)
		}
	}
	for _, r := range resources {
		add(r)
	}
	for _, r := range resources {
		addNested(r, r.Fields)
	}

	for _, name := range releases {
		facts := behaviorFacts{
			Writes:      map[string]behaviorWrites{},
			Empty:       map[string]map[string]behaviorEmptyDisposition{},
			EmptyWhen:   map[string]map[string]map[string]behaviorEmptyDisposition{},
			Discarded:   map[string][]string{},
			Ownership:   map[string]map[string][]string{},
			UISendsWhen: map[string]map[string][]map[string]string{},
			ReadOnly:    map[string][]string{},
		}
		for _, r := range all {
			if err := facts.add(r, name); err != nil {
				return nil, fmt.Errorf("%s on %s: %w", r.Name, name, err)
			}
		}
		sdk.releases = append(sdk.releases, behaviorRelease{release: name, facts: facts})
	}
	return sdk, nil
}

// modelledFields drops the wires a controller was measured on that the Go
// types do not carry.
func modelledFields(fields []meta.FieldMeta) []meta.FieldMeta {
	var out []meta.FieldMeta
	for _, field := range fields {
		if field.GoName == "" {
			continue
		}
		field.Fields = modelledFields(field.Fields)
		out = append(out, field)
	}
	return out
}

// project resolves the structs a policy names.
func (sdk *SDK) project(rules policy) (projection, error) {
	if len(rules.SDKStructs) == 0 {
		return projection{}, fmt.Errorf("the policy for %s names no sdk_structs", rules.Resource)
	}
	pkg := rules.SDKPackage
	if pkg == "" {
		pkg = "unifi"
	}
	found := make([]meta.ResourceMeta, 0, len(rules.SDKStructs))
	for _, name := range rules.SDKStructs {
		r, ok := sdk.structs[pkg+"."+name]
		if !ok {
			return projection{}, fmt.Errorf("go-unifi describes no type %s in %s", name, pkg)
		}
		found = append(found, r)
	}
	return projection{Lead: found[0], Companions: found[1:]}, nil
}

// add files what release was measured to do with r under r's SDK name, each
// field at its dotted wire path, "[]" after an array of objects.
func (facts behaviorFacts) add(r meta.ResourceMeta, release string) error {
	branches := func(set meta.BranchSet) []string {
		out := []string{}
		for i, branch := range r.Branches {
			if set&(1<<i) != 0 {
				out = append(out, branch)
			}
		}
		return out
	}
	writes := behaviorWrites{
		MinItems:             map[string]int{},
		AppliesWhen:          map[string][]string{},
		ControllerPopulates:  map[string][]string{},
		Enums:                map[string]behaviorEnum{},
		Ranges:               map[string]meta.Range{},
		RequiredOnCreateWhen: map[string][]string{},
		Mirrors:              map[string]string{},
		SideEffects:          map[string]string{},
		StoredWhenWritten:    map[string]string{},
	}
	for _, m := range r.Measured {
		if !m.Releases.Has(release) {
			continue
		}
		writes.NotServed = m.NotServed
		writes.Branches = branches(m.Branches)
		for _, required := range m.CreateRequiredWhen {
			writes.RequiredOnCreateWhen[required.When] = required.Fields
		}
	}
	empty := map[string]behaviorEmptyDisposition{}
	emptyWhen := map[string]map[string]behaviorEmptyDisposition{}
	ownership := map[string][]string{}
	uiSends := map[string][]map[string]string{}
	var walk func(fields []meta.FieldMeta, prefix string) error
	walk = func(fields []meta.FieldMeta, prefix string) error {
		for _, field := range fields {
			path := prefix + field.Wire
			child := path + "."
			if field.Type == structuralObjectArray {
				child = path + "[]."
			}
			if err := walk(field.Fields, child); err != nil {
				return err
			}
			for _, m := range field.Measured {
				if !m.Releases.Has(release) {
					continue
				}
				if m.RequiredOnCreate {
					writes.RequiredOnCreate = append(writes.RequiredOnCreate, path)
				}
				if m.MinItems != 0 {
					writes.MinItems[path] = m.MinItems
				}
				if m.Range != nil {
					writes.Ranges[path] = *m.Range
				}
				if m.Enum != nil {
					accepted := map[string]string{}
					for _, pair := range m.Enum.Accepted {
						accepted[pair[0]] = pair[1]
					}
					writes.Enums[path] = behaviorEnum{Accepted: accepted}
				}
				if m.ValueTried {
					writes.ValueTried = append(writes.ValueTried, path)
				}
				if m.AbsentWhenUnset {
					writes.AbsentWhenUnset = append(writes.AbsentWhenUnset, path)
				}
				if m.Swept || m.DeclaredOn != 0 { // written on each branch, or declared by the controller
					writes.AppliesWhen[path] = branches(m.StoredOn | m.DeclaredOn)
				}
				if m.RefusedEverywhere {
					writes.RefusedEverywhere = append(writes.RefusedEverywhere, path)
				}
				for _, branch := range branches(m.PopulatedOn) {
					writes.ControllerPopulates[branch] = append(writes.ControllerPopulates[branch], path)
				}
				if m.Mirrors != "" {
					writes.Mirrors[path] = m.Mirrors
				}
				if m.SideEffects != "" {
					writes.SideEffects[path] = m.SideEffects
				}
				if m.Written != "" {
					writes.StoredWhenWritten[path] = m.Written
				}
				if m.ReadOnly {
					facts.ReadOnly[r.Name] = append(facts.ReadOnly[r.Name], path)
				}
				if m.Discarded {
					facts.Discarded[r.Name] = append(facts.Discarded[r.Name], path)
				}
				if m.Owns != nil {
					ownership[path] = m.Owns
				}
				if m.Empty != "" {
					empty[path] = behaviorEmptyDisposition{Empty: m.Empty, Omit: m.Omit}
				}
				for _, c := range m.EmptyWhen {
					if emptyWhen[path] == nil {
						emptyWhen[path] = map[string]behaviorEmptyDisposition{}
					}
					emptyWhen[path][c.When] = behaviorEmptyDisposition{Empty: c.Empty, Omit: c.Omit}
				}
				for _, condition := range m.UISends {
					pairs, err := parseBranchKey(condition)
					if err != nil {
						return fmt.Errorf("%s: %w", path, err)
					}
					uiSends[path] = append(uiSends[path], pairs)
				}
			}
		}
		return nil
	}
	if err := walk(r.Fields, ""); err != nil {
		return err
	}
	facts.Writes[r.Name] = writes
	facts.Empty[r.Name] = empty
	facts.EmptyWhen[r.Name] = emptyWhen
	facts.Ownership[r.Name] = ownership
	facts.UISendsWhen[r.Name] = uiSends
	return nil
}
