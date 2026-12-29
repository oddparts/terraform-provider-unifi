package providercompiler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/cmdio"
	"oddparts.dev/go-unifi/meta"
)

// behaviorRanges resolves the artifact's measured ranges for the surface's
// lead struct, keyed by the dotted structural path the policy build uses
// ("[]" dropped, as for min_items). A range becomes a schema validator, and
// one configuration has to validate against every release that serves the
// type, so the span is the intersection: the largest minimum and the
// smallest maximum. A field that some serving release publishes no range for
// gets none, and a notice says which releases left it out. A path the
// catalog does not observe is refused, as an unobserved min_items path is.
// Nil when the surface never writes.
func behaviorRanges(
	releases []behaviorRelease,
	kind SurfaceKind,
	surface string,
	source projection,
	sourceFields map[string]meta.FieldMeta,
) (map[string]meta.Range, []string, error) {
	if kind != ManagedResource {
		return nil, nil, nil
	}
	serving := servingReleases(releases, source)
	perRelease := make([]map[string]meta.Range, len(serving))
	wires := map[string]struct{}{}
	for i, release := range serving {
		perRelease[i] = map[string]meta.Range{}
		for wire, bounds := range release.facts.Writes[source.Lead.Name].Ranges {
			if bounds.Min > bounds.Max {
				return nil, nil, fmt.Errorf(
					"the behaviour artifact for %s records a range on %q of %s whose minimum %d exceeds its maximum %d",
					release.release, wire, source.Lead.GoType, bounds.Min, bounds.Max)
			}
			if !requiredWireObserved(sourceFields, "", wire) {
				return nil, nil, fmt.Errorf(
					"the behaviour artifact records a range on %q of %s, but the catalog does not "+
						"observe that field; the facts and the structs disagree",
					wire, source.Lead.GoType)
			}
			perRelease[i][wire] = bounds
			wires[wire] = struct{}{}
		}
	}

	var notices []string
	resolved := map[string]meta.Range{}
	for _, wire := range cmdio.SortedKeys(wires) {
		var span meta.Range
		var published, missing []string
		for i, release := range serving {
			bounds, ok := perRelease[i][wire]
			if !ok {
				missing = append(missing, release.release)
				continue
			}
			if len(published) == 0 {
				span = bounds
			} else {
				span.Min = max(span.Min, bounds.Min)
				span.Max = min(span.Max, bounds.Max)
			}
			published = append(published, release.release)
		}
		if len(missing) > 0 {
			notices = append(notices, fmt.Sprintf(
				"%s: measured range on %q is published for release %s but not %s, which also serves %s; "+
					"no range validator was derived",
				surface, wire, strings.Join(published, ", "), strings.Join(missing, ", "), source.Lead.GoType))
			continue
		}
		if span.Min > span.Max {
			return nil, nil, fmt.Errorf(
				"the measured ranges on %q of %s do not overlap across releases %s; "+
					"no value validates against all of them",
				wire, source.Lead.GoType, strings.Join(published, ", "))
		}
		path := strings.ReplaceAll(wire, "[]", "")
		if _, duplicate := resolved[path]; duplicate {
			return nil, nil, fmt.Errorf(
				"the behaviour artifact records two ranges of %s that resolve to the field %q",
				source.Lead.GoType, path)
		}
		resolved[path] = span
	}
	if len(resolved) == 0 {
		return nil, notices, nil
	}
	return resolved, notices, nil
}

// rangeWalk carries what applying measured ranges needs across the policy
// field tree.
type rangeWalk struct {
	surface string
	ranges  map[string]meta.Range
	// settled records every path the walk decided, applied or not, so the
	// caller can name a range whose field the walk never reached.
	settled map[string]bool
	notices *[]string
}

// applyRangeValidators folds each measured range into the policy field at its
// structural path as int64validator.Between(min, max), laid into the field's
// own attribute before the build reads it, the way min_items validators are.
//
// Only a number attribute takes one. A string attribute may hold a value a
// numeric range would refuse (a port list or span such as "80,443" or
// "8000-8010"), and a collection's range does not say whether it bounds the
// collection or its elements, so those get a notice instead. A field whose
// policy sets "validators": "none" keeps that exception. Where the SDK's
// constraint table already derives a Between for the field, the range adds
// nothing when the bounds agree and is refused when they differ; a hand
// Between in policy is refused as every derived validator refuses its hand
// twin.
func applyRangeValidators(walk rangeWalk, fields []fieldPolicy, observed []meta.FieldMeta, prefix string) error {
	for i := range fields {
		field := &fields[i]
		if field.StructuralName == "" || field.StructuralSource != "" {
			continue
		}
		structural, found := structuralMemberField(observed, field.StructuralName)
		if !found {
			continue
		}
		path := field.StructuralName
		if prefix != "" {
			path = prefix + "." + field.StructuralName
		}
		if span, measured := walk.ranges[path]; measured && field.Disposition == "managed" {
			if err := applyRangeValidator(walk, field, structural, path, span); err != nil {
				return err
			}
			walk.settled[path] = true
		}
		if len(field.Fields) > 0 && structuralIsObject(structural.Type) {
			if err := applyRangeValidators(walk, field.Fields, structural.Fields, path); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyRangeValidator(walk rangeWalk, field *fieldPolicy, structural meta.FieldMeta, path string, span meta.Range) error {
	owner := walk.surface + "." + path
	terraformType := field.TerraformType
	if terraformType == "" {
		terraformType = structural.Type
	}
	if _, collection := structuralElementType(structural.Type); collection {
		*walk.notices = append(*walk.notices, fmt.Sprintf(
			"%s: measured range %d..%d is not derived into a validator: the field is a collection, "+
				"and the range does not say whether it bounds the collection or each element",
			owner, span.Min, span.Max))
		return nil
	}
	if terraformType == "string" {
		*walk.notices = append(*walk.notices, fmt.Sprintf(
			"%s: measured range %d..%d is not derived into a validator: the attribute is a string, "+
				"which may hold a value a numeric range would refuse (a list or span such as \"80,443\" or \"8000-8010\")",
			owner, span.Min, span.Max))
		return nil
	}
	if terraformType != "int64" {
		*walk.notices = append(*walk.notices, fmt.Sprintf(
			"%s: measured range %d..%d is not derived into a validator: the attribute is terraform type %q, not int64",
			owner, span.Min, span.Max, terraformType))
		return nil
	}
	suppressed, err := validatorsSuppressed(owner, field.Attribute)
	if err != nil {
		return err
	}
	if suppressed {
		return nil
	}
	schemaDefinition := fmt.Sprintf("int64validator.Between(%s, %s)",
		strconv.FormatInt(span.Min, 10), strconv.FormatInt(span.Max, 10))
	if constraintDefinition, _, ok := betweenSchemaDefinition(terraformType, structural.Constraint); ok {
		if constraintDefinition == schemaDefinition {
			return nil
		}
		return fmt.Errorf(
			"field %q: go-unifi's constraint table and its measured range disagree on the bounds; "+
				"one attribute cannot carry both:\n  constraint: %s\n  measured:   %s",
			owner, constraintDefinition, schemaDefinition)
	}
	imports := []customValidatorImport{
		{Path: "github.com/hashicorp/terraform-plugin-framework-validators/int64validator"},
	}
	injected, err := appendDerivedValidator(owner, field.Attribute, schemaDefinition, imports, betweenConflictMarkers, "Between")
	if err != nil {
		return err
	}
	field.Attribute = injected
	return nil
}

// rangeNotices names each measured range the walk never reached: a field the
// policy omits, claims, groups or flattens has no single attribute to carry
// the validator.
func rangeNotices(surface string, ranges map[string]meta.Range, settled map[string]bool) []string {
	var paths []string
	for path := range ranges {
		if !settled[path] {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	notices := make([]string, 0, len(paths))
	for _, path := range paths {
		span := ranges[path]
		notices = append(notices, fmt.Sprintf(
			"%s: measured range %d..%d on %q is observed but its field is not a managed attribute in "+
				"policy (omitted, claimed, or grouped); no range validator was derived",
			surface, span.Min, span.Max, path))
	}
	return notices
}
