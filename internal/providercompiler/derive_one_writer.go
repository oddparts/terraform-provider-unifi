package providercompiler

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"oddparts.dev/go-unifi/meta"
)

// reasonOneWriter is the mapping report's reason for an attribute served
// Computed-only because writing it would also change a stored value another
// surface already writes. Targets names those values and ManagedBy the
// attributes that write them.
const reasonOneWriter = "one_writer"

// reasonNotModelled is the mapping report's reason for a mirrors or
// side_effects target whose type go-unifi describes but whose field its
// definitions do not carry (SettingMdns.enabled_for): no surface can write
// the value, so nothing holds the field, but the fact stays visible.
const reasonNotModelled = "not modelled: no incumbent"

// unmodelledTarget is one target of a surface field's write that names a
// field go-unifi does not model. StructuralName is qualified as a
// computed_only row's is.
type unmodelledTarget struct {
	StructuralName string `json:"structural_name"`
	Target         string `json:"target"`
	Reason         string `json:"reason"`
}

// sharedNone is what go-unifi publishes in mirrors and side_effects for a
// field whose write moved nothing elsewhere.
const sharedNone = "none"

// oneWriterNote ends the description of an attribute the one-writer rule
// holds Computed-only, naming the attributes that write the value instead.
func oneWriterNote(managedBy []string) string {
	return "Read-only: writing it also changes " + joinNames(managedBy) +
		", which another resource manages."
}

func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// sharedWrite is one attribute a surface writes whose stored value some
// published mirrors or side_effects fact names. Field is spelled as go-unifi
// spells a target, "<Go type>.<wire field>"; Attribute is the Terraform path
// within the surface. Other surfaces' compiles read these from the committed
// mapping reports to find who already writes a value.
type sharedWrite struct {
	Field     string `json:"field"`
	Attribute string `json:"attribute"`
}

// parseSharedTargets splits one mirrors or side_effects value into its
// targets. "none" is no target; anything else is a comma-joined list of
// "<Go type>.<wire field>".
func parseSharedTargets(owner, value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == sharedNone {
		return nil, nil
	}
	var targets []string
	for _, target := range strings.Split(value, ",") {
		target = strings.TrimSpace(target)
		goType, wire, found := strings.Cut(target, ".")
		if !found || goType == "" || wire == "" {
			return nil, fmt.Errorf("behaviour artifact: %s names %q, which is not \"<Go type>.<wire field>\" or %q",
				owner, target, sharedNone)
		}
		targets = append(targets, target)
	}
	return targets, nil
}

// sharedTargets unions, per wire path of sdkType, the targets its mirrors and
// side_effects name on every release serving the type. A mirror and a side
// effect constrain alike: either way a write reaches a value the target's
// writer also sets.
func sharedTargets(releases []behaviorRelease, sdkType string) (map[string][]string, error) {
	union := map[string]map[string]bool{}
	for _, release := range releases {
		writes, measured := release.facts.Writes[sdkType]
		if !measured || writes.NotServed != "" {
			continue
		}
		for family, facts := range map[string]map[string]string{"mirrors": writes.Mirrors, "side_effects": writes.SideEffects} {
			for path, value := range facts {
				targets, err := parseSharedTargets(fmt.Sprintf("%s %s.%s on %s", family, sdkType, path, release.release), value)
				if err != nil {
					return nil, err
				}
				for _, target := range targets {
					if union[path] == nil {
						union[path] = map[string]bool{}
					}
					union[path][target] = true
				}
			}
		}
	}
	out := make(map[string][]string, len(union))
	for path, targets := range union {
		out[path] = sortedSet(targets)
	}
	return out, nil
}

// namedSharedTargets is every target any type's mirrors or side_effects
// names on any release: the values whose writers a surface records.
//
// Every target's type has to be one the SDK names. A surface keys its fields
// by that same name, so a target spelled any other way would match no surface
// and the rule would let a second writer through without a word.
func namedSharedTargets(releases []behaviorRelease, known map[string]map[string]bool) (map[string]bool, error) {
	named := map[string]bool{}
	for _, release := range releases {
		for _, sdkType := range slices.Sorted(maps.Keys(release.facts.Writes)) {
			writes := release.facts.Writes[sdkType]
			for _, family := range []struct {
				name  string
				facts map[string]string
			}{{"mirrors", writes.Mirrors}, {"side_effects", writes.SideEffects}} {
				for _, field := range slices.Sorted(maps.Keys(family.facts)) {
					owner := fmt.Sprintf("%s %s.%s on %s", family.name, sdkType, field, release.release)
					targets, err := parseSharedTargets(owner, family.facts[field])
					if err != nil {
						return nil, err
					}
					for _, target := range targets {
						goType, _, _ := strings.Cut(target, ".")
						if _, ok := known[goType]; !ok {
							return nil, fmt.Errorf("behaviour artifact: %s names %q, but go-unifi "+
								"describes no type %s, so no surface's fields can be matched to it; the SDK has "+
								"to describe the type before the provider can tell who else writes it",
								owner, target, goType)
						}
						named[target] = true
					}
				}
			}
		}
	}
	return named, nil
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// writerIndex maps a "<Go type>.<wire field>" to the attributes on other
// surfaces that write it, as resource.attribute.
type writerIndex map[string][]string

// otherSurfaceWriters reads the shared_writes of every committed mapping
// report except the compiled surface's own. A field another surface's
// compile held Computed-only is no writer there and is not listed, so the
// surface that wrote a value first stays its writer. A regeneration that
// changes a writer settles on the next go generate pass.
func otherSurfaceWriters(reports map[string][]byte, resource string) (writerIndex, error) {
	index := writerIndex{}
	for _, name := range slices.Sorted(maps.Keys(reports)) {
		var report struct {
			Resource     string        `json:"resource"`
			SharedWrites []sharedWrite `json:"shared_writes"`
		}
		if err := json.Unmarshal(reports[name], &report); err != nil {
			return nil, fmt.Errorf("mapping report %s: %w", name, err)
		}
		if report.Resource == resource {
			continue
		}
		for _, write := range report.SharedWrites {
			index[write.Field] = append(index[write.Field], report.Resource+"."+write.Attribute)
		}
	}
	for field := range index {
		sort.Strings(index[field])
		index[field] = slices.Compact(index[field])
	}
	return index, nil
}

// oneWriterFacts is what the rule needs while one surface compiles: the
// targets each of its fields' writes reach, per SDK type key, and who else
// writes each target.
type oneWriterFacts struct {
	targets map[string]map[string][]string
	writers writerIndex
	named   map[string]bool
	// wires is each SDK type's modelled top-level wires.
	wires map[string]map[string]bool
}

// modelled reports whether target, "<type>.<wire path>", names a field its
// type's definitions carry. A dotted path is judged by its first segment.
func (f oneWriterFacts) modelled(target string) bool {
	sdkType, path, _ := strings.Cut(target, ".")
	wire, _, _ := strings.Cut(path, ".")
	return f.wires[sdkType][strings.TrimSuffix(wire, "[]")]
}

// incumbents returns the targets of sdkType's path that another surface
// already writes, and the attributes writing them. Both empty when nothing
// constrains the field: no fact, "none" everywhere, or no settable mapping
// of any target elsewhere.
func (f oneWriterFacts) incumbents(sdkType, path string) (targets, managedBy []string) {
	seen := map[string]bool{}
	for _, target := range f.targets[sdkType][path] {
		writers := f.writers[target]
		if len(writers) == 0 {
			continue
		}
		targets = append(targets, target)
		for _, writer := range writers {
			seen[writer] = true
		}
	}
	return targets, sortedSet(seen)
}

// behaviorOneWriterFacts resolves the facts for every struct the surface
// projects, keyed as omissionOwners keys them.
func behaviorOneWriterFacts(sdk *SDK, kind SurfaceKind, source projection, reports map[string][]byte, resource string) (oneWriterFacts, error) {
	if kind != ManagedResource {
		return oneWriterFacts{}, nil
	}
	named, err := namedSharedTargets(sdk.releases, sdk.wires)
	if err != nil || len(named) == 0 {
		return oneWriterFacts{}, err
	}
	facts := oneWriterFacts{targets: map[string]map[string][]string{}, named: named, wires: sdk.wires}
	for _, owner := range omissionOwners(source) {
		targets, err := sharedTargets(sdk.releases, owner.Name)
		if err != nil {
			return oneWriterFacts{}, err
		}
		facts.targets[owner.Name] = targets
	}
	facts.writers, err = otherSurfaceWriters(reports, resource)
	if err != nil {
		return oneWriterFacts{}, err
	}
	return facts, nil
}

// settableBody reports whether an attribute body takes a value from
// configuration.
func settableBody(attribute json.RawMessage) (bool, error) {
	if len(attribute) == 0 {
		return false, nil
	}
	var body struct {
		Disposition string `json:"computed_optional_required"`
	}
	if err := json.Unmarshal(attribute, &body); err != nil {
		return false, err
	}
	switch body.Disposition {
	case "optional", "required", "computed_optional":
		return true, nil
	}
	return false, nil
}

// mappedWrite is one managed attribute of the compiled surface, located by
// its SDK type key, its artifact path and its Terraform path.
type mappedWrite struct {
	sdkType string
	path    string
	// structural is path qualified by the companion it belongs to.
	structural string
	attribute  string
	settable   bool
	derived    bool
}

// surfaceMappedWrites walks the policy's managed fields and grouping members
// after settability has been derived, so a derived field reads as what it
// will be served as.
func surfaceMappedWrites(rules policy, source projection, requiredWires map[string]struct{}) ([]mappedWrite, error) {
	owners := omissionOwners(source)
	var out []mappedWrite
	var walk func(fields []fieldPolicy, observed []meta.FieldMeta, sdkType, qualifier, pathPrefix, attributePrefix string, writable bool) error
	walk = func(fields []fieldPolicy, observed []meta.FieldMeta, sdkType, qualifier, pathPrefix, attributePrefix string, writable bool) error {
		for _, field := range fields {
			if field.StructuralName == "" || field.Disposition != "managed" {
				continue
			}
			structural, found := structuralMemberField(observed, field.StructuralName)
			if !found {
				continue
			}
			path := joinPath(pathPrefix, field.StructuralName)
			attribute := joinPath(attributePrefix, field.TerraformName)
			settable, err := settableBody(field.Attribute)
			if err != nil {
				return fmt.Errorf("%s.%s attribute: %w", rules.Resource, attribute, err)
			}
			if pathPrefix == "" {
				if _, required := requiredWires[qualifyField(field.StructuralSource, field.StructuralName)]; required {
					settable = true
				}
			}
			settable = settable && writable
			out = append(out, mappedWrite{
				sdkType: sdkType, path: path, structural: qualifyField(qualifier, path), attribute: attribute,
				settable: settable, derived: field.Settability != "",
			})
			child := path
			if structural.Type == structuralObjectArray {
				child += "[]"
			}
			// A block takes configuration without a disposition of its own.
			childWritable := writable && (settable || blockNesting(field.TerraformType) != "")
			if err := walk(field.Fields, structural.Fields, sdkType, qualifier, child, attribute, childWritable); err != nil {
				return err
			}
		}
		return nil
	}
	for _, field := range rules.Fields {
		owner := owners[field.StructuralSource]
		if err := walk([]fieldPolicy{field}, owner.Fields, owner.Name, field.StructuralSource, "", "", true); err != nil {
			return nil, err
		}
	}
	for _, grouping := range rules.Groupings {
		writable := true // a block takes configuration
		if len(grouping.Attribute) > 0 {
			settable, err := settableBody(grouping.Attribute)
			if err != nil {
				return nil, fmt.Errorf("%s.%s attribute: %w", rules.Resource, grouping.TerraformName, err)
			}
			writable = settable
		}
		for _, member := range grouping.Members {
			owner := owners[member.StructuralSource]
			if err := walk([]fieldPolicy{{
				StructuralName:   member.StructuralName,
				StructuralSource: member.StructuralSource,
				TerraformName:    member.TerraformName,
				TerraformType:    member.TerraformType,
				Disposition:      member.Disposition,
				Attribute:        member.Attribute,
				Fields:           member.Fields,
				Settability:      member.Settability,
			}}, owner.Fields, owner.Name, member.StructuralSource, "", grouping.TerraformName, writable); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func joinPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// applyOneWriterRule finishes the rule once derivation has run. It records
// which of the surface's settable attributes write a value some fact names,
// for other surfaces' compiles to read, and refuses a hand-declared settable
// attribute whose write reaches a value another surface already writes: the
// compiler cannot take settability from a field the policy decides, and
// serving both would give one stored value two writers that undo each
// other. Mark it "settability": "derived" and the compiler serves it
// Computed-only.
//
// It also lists every target of a mapped field's write that names a field
// go-unifi does not model. Such a value has no incumbent and constrains
// nothing, but the report says so rather than let the match fail unseen.
func applyOneWriterRule(
	facts oneWriterFacts, rules policy, source projection, requiredWires map[string]struct{},
) ([]sharedWrite, []unmodelledTarget, error) {
	if len(facts.named) == 0 {
		return nil, nil, nil
	}
	writes, err := surfaceMappedWrites(rules, source, requiredWires)
	if err != nil {
		return nil, nil, err
	}
	var shared []sharedWrite
	var unmodelled []unmodelledTarget
	for _, write := range writes {
		for _, target := range facts.targets[write.sdkType][write.path] {
			if !facts.modelled(target) {
				unmodelled = append(unmodelled, unmodelledTarget{
					StructuralName: write.structural, Target: target, Reason: reasonNotModelled,
				})
			}
		}
		if !write.settable {
			continue
		}
		if !write.derived {
			if targets, managedBy := facts.incumbents(write.sdkType, write.path); len(targets) > 0 {
				return nil, nil, fmt.Errorf("%s.%s is declared settable, but go-unifi records that writing it also "+
					"changes %s, which %s already writes; mark it \"settability\": \"derived\"",
					rules.Resource, write.attribute, strings.Join(targets, ", "), joinNames(managedBy))
			}
		}
		field := write.sdkType + "." + write.path
		if facts.named[field] {
			shared = append(shared, sharedWrite{Field: field, Attribute: write.attribute})
		}
	}
	slices.SortFunc(shared, func(a, b sharedWrite) int {
		if c := strings.Compare(a.Field, b.Field); c != 0 {
			return c
		}
		return strings.Compare(a.Attribute, b.Attribute)
	})
	slices.SortFunc(unmodelled, func(a, b unmodelledTarget) int {
		if c := strings.Compare(a.StructuralName, b.StructuralName); c != 0 {
			return c
		}
		return strings.Compare(a.Target, b.Target)
	})
	return shared, unmodelled, nil
}
