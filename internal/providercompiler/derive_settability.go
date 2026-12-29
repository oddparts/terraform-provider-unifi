package providercompiler

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// settabilityDerived is the one value a policy field's settability may take:
// whether the attribute is Optional+Computed or Computed-only is then the
// compiler's to decide from the behaviour artifact, never the policy's.
const settabilityDerived = "derived"

// reasonSettabilityUnmeasured is the mapping report's reason for an attribute
// served Computed-only because go-unifi publishes no evidence that the
// controller takes a written value for it.
const reasonSettabilityUnmeasured = "settability unmeasured"

// settabilityUnmeasuredNote ends the description of every attribute derived
// Computed-only, so the documentation says why it cannot be set.
const settabilityUnmeasuredNote = "Read-only in this provider."

// reasonReadOnly is the mapping report's reason for an attribute served
// Computed-only because go-unifi's ReadOnly lists it: the controller keeps
// its own value whatever a write sends. Releases names where it holds when
// not every serving release lists it. Also an omission reason.
const reasonReadOnly = "read_only"

// readOnlyNote takes settabilityUnmeasuredNote's place where go-unifi says
// the field is read-only.
const readOnlyNote = "Read-only: the controller does not take a written value."

// reasonRefusedWhenWritten is the mapping report's reason for an attribute
// served Computed-only because go-unifi measured the controller refusing a
// write of it on a serving release. Detail quotes the verdict.
const reasonRefusedWhenWritten = "refused_when_written"

// refusedNote takes settabilityUnmeasuredNote's place where go-unifi measured
// the controller refusing a write, quoting its verdict.
func refusedNote(verdict string) string {
	return "Read-only: the controller refuses a written value (" +
		strings.TrimPrefix(verdict, storedRefusedPrefix) + ")."
}

// storedRefusedPrefix starts a stored_when_written outcome the controller
// refused. "stored" and "accepted, not stored as sent" put no constraint on
// settability.
const storedRefusedPrefix = "refused "

// storedRefusal returns the controller's verdict when outcome records a
// refused write: the outcome up to the parenthesised account of what was
// sent ("refused 400 api.err.Invalid").
func storedRefusal(outcome string) (string, bool) {
	if !strings.HasPrefix(outcome, storedRefusedPrefix) {
		return "", false
	}
	verdict, _, _ := strings.Cut(outcome, " (")
	return strings.TrimSpace(verdict), true
}

// settabilityEvidence is, per release, the wire paths go-unifi publishes
// evidence of a written value for: a measured accepted spelling that reads
// back as a value, a value verdict, an absent-when-unset fact, a measured
// range, or a create refused without the field. Paths are the artifact's own: dotted into an object
// member, "[]" after an array of objects (interfaces[].authentication_type).
type settabilityEvidence struct {
	release string
	paths   map[string]bool
	// readOnly is the release's ReadOnly for the type, which outranks any
	// evidence in paths.
	readOnly map[string]bool
	// refused maps a path to the controller's verdict where the release's
	// stored_when_written records a write refused. Like readOnly it
	// outranks any evidence in paths. Read only for a settings section; see
	// sectionSettabilityEvidence.
	refused map[string]string
}

// behaviorSettabilityEvidence collects the evidence for the surface's lead
// struct on every release that serves it.
func behaviorSettabilityEvidence(behavior []byte, source bootstrap) ([]settabilityEvidence, error) {
	releases, err := decodeBehaviorReleases(behavior)
	if err != nil {
		return nil, err
	}
	return settabilityEvidenceFor(servingReleases(releases, source), leadBehaviorKey(source), false), nil
}

// sectionSettabilityEvidence collects the evidence for a companion struct,
// keyed sdkType in go-unifi's tables, on every release that serves it. On
// unifi_setting each companion is a settings section, and there the
// stored_when_written outcomes count: go-unifi measures a section by
// writing back the value it holds, so a refusal is the controller refusing
// the field itself. Elsewhere go-unifi writes a placeholder value ("probe"),
// whose refusal says nothing about a real one, so the lead struct does not
// read them.
func sectionSettabilityEvidence(releases []behaviorRelease, sdkType string) []settabilityEvidence {
	serving := make([]behaviorRelease, 0, len(releases))
	for _, release := range releases {
		if release.facts.Writes[sdkType].NotServed == "" {
			serving = append(serving, release)
		}
	}
	return settabilityEvidenceFor(serving, sdkType, true)
}

// settabilityEvidenceFor collects sdkType's evidence on each of releases.
func settabilityEvidenceFor(releases []behaviorRelease, sdkType string, readStored bool) []settabilityEvidence {
	var out []settabilityEvidence
	for _, release := range releases {
		writes := release.facts.Writes[sdkType]
		paths := map[string]bool{}
		for path, vocabulary := range writes.Enums {
			if vocabulary.roundTrips() {
				paths[path] = true
			}
		}
		for path := range writes.Ranges {
			paths[path] = true
		}
		for path := range writes.ValueVerdicts {
			paths[path] = true
		}
		for _, path := range writes.AbsentWhenUnset {
			paths[path] = true
		}
		for _, path := range writes.RequiredOnCreate {
			paths[path] = true
		}
		for _, branch := range writes.RequiredOnCreateWhen {
			for _, path := range branch {
				paths[path] = true
			}
		}
		readOnly := map[string]bool{}
		for _, path := range release.facts.ReadOnly[sdkType] {
			readOnly[path] = true
		}
		refused := map[string]string{}
		if readStored {
			for path, outcome := range writes.StoredWhenWritten {
				if verdict, ok := storedRefusal(outcome); ok {
					refused[path] = verdict
				}
			}
		}
		out = append(out, settabilityEvidence{
			release: release.release, paths: paths, readOnly: readOnly, refused: refused,
		})
	}
	return out
}

// readBackAbsent is how the behaviour artifact records a read that returned
// nothing for a stored spelling.
const readBackAbsent = "<nil>"

// roundTrips reports whether some accepted spelling reads back as a value. A
// spelling the controller stores but reads back as nothing is no evidence the
// provider can manage the field: Terraform would plan the configured value,
// read null, and refuse the apply as an inconsistent result.
func (e behaviorEnum) roundTrips() bool {
	for _, readBack := range e.Accepted {
		if readBack != "" && readBack != readBackAbsent {
			return true
		}
	}
	return false
}

// settableEverywhere reports whether every serving release carries evidence
// for path. A field writable on only some releases is Computed-only: one
// configuration has to work against every release the SDK serves. No serving
// release at all is no evidence.
func settableEverywhere(evidence []settabilityEvidence, path string) bool {
	if len(evidence) == 0 {
		return false
	}
	for _, release := range evidence {
		if !release.paths[path] {
			return false
		}
	}
	return true
}

// readOnlyOn names the serving releases whose ReadOnly lists path. One is
// enough to serve the field Computed-only: a configuration has to work
// against every release.
func readOnlyOn(evidence []settabilityEvidence, path string) []string {
	var releases []string
	for _, release := range evidence {
		if release.readOnly[path] {
			releases = append(releases, release.release)
		}
	}
	return releases
}

// refusedOn names the serving releases whose stored_when_written records a
// write of path refused, and the verdicts, deduplicated in release order.
// One release is enough to serve the field Computed-only.
func refusedOn(evidence []settabilityEvidence, path string) (releases, verdicts []string) {
	for _, release := range evidence {
		verdict, refused := release.refused[path]
		if !refused {
			continue
		}
		releases = append(releases, release.release)
		if !slices.Contains(verdicts, verdict) {
			verdicts = append(verdicts, verdict)
		}
	}
	return releases, verdicts
}

// settabilityWalk carries what deriving one field needs from its ancestors.
type settabilityWalk struct {
	surface  string
	sdkType  string
	evidence []settabilityEvidence
	// oneWriter holds the facts for the one-writer rule; see
	// applyOneWriterRule.
	oneWriter oneWriterFacts
	// readOnly collects the outermost Computed-only attribute of each
	// derivation, keyed as the mapping report keys an omitted member.
	readOnly *[]omittedMapping
}

// applyDerivedSettability rewrites the attribute body of every policy field
// marked settability "derived": Optional+Computed where every serving release
// carries evidence that the controller takes a written value, Computed-only
// otherwise. It recurses into object members.
//
// Two plan modifiers come with the disposition. A settable attribute keeps
// its prior value when the configuration leaves it out, so the plan carries
// what the controller holds rather than an unknown. A Computed-only member of
// an object the provider writes keeps its prior value too, because the
// object is written whole: the encoder sends the plan's copy back, and an
// unknown would clear it. A top-level Computed-only attribute is never
// written and may change between reads (a hit counter), so it plans unknown.
//
// A Computed-only member of a list element plans unknown too. Terraform pairs
// a list's elements with prior state by position, so a prior-value modifier
// would hand one element's value to whichever element now sits in its place.
// The descriptor carries such a member itself, matching elements by key.
func applyDerivedSettability(
	walk settabilityWalk,
	fields []fieldPolicy,
	observed []bootstrapField,
	artifactPrefix, reportPrefix string,
	nested, underReadOnly bool,
) error {
	for i := range fields {
		field := &fields[i]
		structural, found := structuralMemberField(observed, field.StructuralName)
		artifactPath, reportPath := field.StructuralName, field.StructuralName
		if nested {
			artifactPath = artifactPrefix + "." + field.StructuralName
			reportPath = reportPrefix + "." + field.StructuralName
		}
		readOnly := underReadOnly
		if field.Settability != "" {
			if !found {
				return fmt.Errorf("%s.%s derives its settability but the catalog does not observe it",
					walk.surface, reportPath)
			}
			settable, err := deriveFieldSettability(walk, field, structural, artifactPath, reportPath, nested, underReadOnly)
			if err != nil {
				return err
			}
			readOnly = !settable
		}
		if len(field.Fields) == 0 || !found {
			continue
		}
		childArtifact := artifactPath
		if structural.Type == structuralObjectArray {
			childArtifact += "[]"
		}
		if err := applyDerivedSettability(walk, field.Fields, structural.Fields,
			childArtifact, reportPath, true, readOnly); err != nil {
			return err
		}
	}
	return nil
}

// deriveFieldSettability decides one field and rewrites its attribute body.
func deriveFieldSettability(
	walk settabilityWalk,
	field *fieldPolicy,
	structural bootstrapField,
	artifactPath, reportPath string,
	nested, underReadOnly bool,
) (bool, error) {
	owner := walk.surface + "." + reportPath
	if field.Settability != settabilityDerived {
		return false, fmt.Errorf("%s declares settability %q; the only value is %q",
			owner, field.Settability, settabilityDerived)
	}
	if field.Disposition != "managed" {
		return false, fmt.Errorf("%s derives its settability but has disposition %q; only a managed field is served",
			owner, field.Disposition)
	}
	if field.StructuralSource != "" {
		return false, fmt.Errorf("%s derives its settability from a companion struct; the behaviour artifact is read for the lead struct only",
			owner)
	}
	if blockNesting(field.TerraformType) != "" {
		return false, fmt.Errorf("%s derives its settability but is declared as a block, which has no disposition", owner)
	}
	body := map[string]json.RawMessage{}
	if len(field.Attribute) > 0 {
		if err := json.Unmarshal(field.Attribute, &body); err != nil {
			return false, fmt.Errorf("%s attribute: %w", owner, err)
		}
	}
	for _, derived := range []string{"computed_optional_required", "plan_modifiers", "default"} {
		if _, present := body[derived]; present {
			return false, fmt.Errorf("%s hand-sets %q, but its settability is derived from the behaviour artifact; "+
				"delete the hand entry", owner, derived)
		}
	}

	readOnlyReleases := readOnlyOn(walk.evidence, artifactPath)
	refusedReleases, verdicts := refusedOn(walk.evidence, artifactPath)
	settable := !underReadOnly && len(readOnlyReleases) == 0 && len(refusedReleases) == 0 &&
		settableEverywhere(walk.evidence, artifactPath)
	// Only one resource may write a stored value. A field that would be
	// settable but whose write also changes a value another surface already
	// writes is the second writer, and is served Computed-only.
	var targets, managedBy []string
	if settable {
		targets, managedBy = walk.oneWriter.incumbents(walk.sdkType, artifactPath)
		settable = len(targets) == 0
	}
	disposition := `"computed"`
	if settable {
		disposition = `"computed_optional"`
	}
	body["computed_optional_required"] = json.RawMessage(disposition)

	if !settable && !underReadOnly {
		note, row := settabilityUnmeasuredNote, omittedMapping{StructuralName: reportPath, Reason: reasonSettabilityUnmeasured}
		switch {
		case len(readOnlyReleases) > 0:
			note, row.Reason = readOnlyNote, reasonReadOnly
			if len(readOnlyReleases) < len(walk.evidence) {
				row.Releases = readOnlyReleases
			}
		case len(refusedReleases) > 0:
			verdict := strings.Join(verdicts, "; ")
			note, row.Reason, row.Detail = refusedNote(verdict), reasonRefusedWhenWritten, verdict
			if len(refusedReleases) < len(walk.evidence) {
				row.Releases = refusedReleases
			}
		case len(targets) > 0:
			note, row.Reason = oneWriterNote(managedBy), reasonOneWriter
			row.Targets, row.ManagedBy = targets, managedBy
		}
		description := note
		if raw, present := body["description"]; present {
			var text string
			if err := json.Unmarshal(raw, &text); err != nil {
				return false, fmt.Errorf("%s description: %w", owner, err)
			}
			if text = strings.TrimSpace(text); text != "" {
				description = text + " " + note
			}
		}
		encoded, err := json.Marshal(description)
		if err != nil {
			return false, err
		}
		body["description"] = encoded
		*walk.readOnly = append(*walk.readOnly, row)
	}

	inList := strings.Contains(artifactPath, "[]")
	if settable || (nested && !underReadOnly && !inList) {
		modifier, err := keepPriorModifier(field, structural)
		if err != nil {
			return false, fmt.Errorf("%s: %w", owner, err)
		}
		body["plan_modifiers"] = modifier
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return false, err
	}
	field.Attribute = encoded
	return settable, nil
}

// keepPriorPackages names the plan modifier package for each specification
// attribute type.
var keepPriorPackages = map[string]string{
	"string":        "stringplanmodifier",
	"bool":          "boolplanmodifier",
	"int64":         "int64planmodifier",
	"float64":       "float64planmodifier",
	"number":        "numberplanmodifier",
	"list":          "listplanmodifier",
	"set":           "setplanmodifier",
	"single_nested": "objectplanmodifier",
	"list_nested":   "listplanmodifier",
	"set_nested":    "setplanmodifier",
}

// keepPriorModifier renders the UseNonNullStateForUnknown modifier for the
// field's specification type. The non-null form, not UseStateForUnknown: a
// null prior stays unknown, so a value the controller fills on write is
// accepted (see TestNoSchemaPlansANullStateAsNull).
func keepPriorModifier(field *fieldPolicy, structural bootstrapField) (json.RawMessage, error) {
	attributeType := field.TerraformType
	switch {
	case structuralIsObject(structural.Type):
		resolved, err := objectTerraformType(*field, structural.Type)
		if err != nil {
			return nil, err
		}
		attributeType = resolved
	case attributeType == "":
		attributeType = structural.Type
	}
	pkg, ok := keepPriorPackages[attributeType]
	if !ok {
		return nil, fmt.Errorf("no plan modifier package for attribute type %q", attributeType)
	}
	return json.Marshal([]map[string]any{{
		"custom": map[string]any{
			"imports": []map[string]string{
				{"path": "github.com/hashicorp/terraform-plugin-framework/resource/schema/" + pkg},
			},
			"schema_definition": pkg + ".UseNonNullStateForUnknown()",
		},
	}})
}

// deriveSurfaceSettability runs the derivation over a policy's top-level
// fields, which are keyed by the lead struct's observed fields, and over its
// grouping members, each keyed by the struct it names. It returns the
// Computed-only rows for the mapping report, sorted. A member of a companion
// struct is reported as Struct.path, as its omitted siblings are.
func deriveSurfaceSettability(
	behavior []byte,
	kind SurfaceKind,
	surface string,
	source bootstrap,
	fields []fieldPolicy,
	groupings []groupingPolicy,
	oneWriter oneWriterFacts,
) ([]omittedMapping, error) {
	if !policyDerivesSettability(fields) && !groupingsDeriveSettability(groupings) {
		return nil, nil
	}
	if kind != ManagedResource {
		return nil, fmt.Errorf("%s derives settability, but a %s has nothing to write; "+
			"declare its attributes computed", surface, kind)
	}
	releases, err := decodeBehaviorReleases(behavior)
	if err != nil {
		return nil, err
	}
	owners := omissionOwners(source)
	var readOnly []omittedMapping
	walk := settabilityWalk{
		surface: surface, sdkType: owners[""].key,
		evidence:  settabilityEvidenceFor(servingReleases(releases, source), owners[""].key, false),
		oneWriter: oneWriter, readOnly: &readOnly,
	}
	if err := applyDerivedSettability(walk, fields, source.Resource.Fields, "", "", false, false); err != nil {
		return nil, err
	}
	for g := range groupings {
		for m := range groupings[g].Members {
			member := &groupings[g].Members[m]
			if member.Settability == "" && !policyDerivesSettability(member.Fields) {
				continue
			}
			owner, known := owners[member.StructuralSource]
			if !known {
				return nil, fmt.Errorf("%s.%s.%s derives its settability from %q, which the bootstrap does not carry",
					surface, groupings[g].TerraformName, member.TerraformName, member.StructuralSource)
			}
			var rows []omittedMapping
			memberWalk := walk
			memberWalk.surface = surface + "." + groupings[g].TerraformName
			memberWalk.sdkType = owner.key
			memberWalk.readOnly = &rows
			if member.StructuralSource != "" {
				memberWalk.evidence = sectionSettabilityEvidence(servingReleases(releases, source), owner.key)
			}
			// The member is decided as a field of its own struct; the
			// grouping it sits in is only where the schema shows it.
			field := []fieldPolicy{{
				StructuralName: member.StructuralName,
				TerraformName:  member.TerraformName,
				TerraformType:  member.TerraformType,
				Disposition:    member.Disposition,
				Attribute:      member.Attribute,
				Fields:         member.Fields,
				Settability:    member.Settability,
			}}
			if err := applyDerivedSettability(memberWalk, field, owner.fields, "", "", false, false); err != nil {
				return nil, err
			}
			member.Attribute, member.Fields = field[0].Attribute, field[0].Fields
			for _, row := range rows {
				if member.StructuralSource != "" {
					row.StructuralName = member.StructuralSource + "." + row.StructuralName
				}
				readOnly = append(readOnly, row)
			}
		}
	}
	slices.SortFunc(readOnly, func(a, b omittedMapping) int {
		return strings.Compare(a.StructuralName, b.StructuralName)
	})
	return readOnly, nil
}

func groupingsDeriveSettability(groupings []groupingPolicy) bool {
	for _, grouping := range groupings {
		for _, member := range grouping.Members {
			if member.Settability != "" || policyDerivesSettability(member.Fields) {
				return true
			}
		}
	}
	return false
}

func policyDerivesSettability(fields []fieldPolicy) bool {
	for _, field := range fields {
		if field.Settability != "" || policyDerivesSettability(field.Fields) {
			return true
		}
	}
	return false
}

// refuseWritableReadOnly refuses a field the policy hand-declares writable
// although go-unifi lists it read-only on a serving release: the provider
// would plan a value the controller keeps its own over. Mark it derived and
// the compiler serves it Computed-only.
func refuseWritableReadOnly(behavior []byte, kind SurfaceKind, surface string, source bootstrap, rules policy) error {
	if kind != ManagedResource {
		return nil
	}
	evidence, err := behaviorSettabilityEvidence(behavior, source)
	if err != nil || len(evidence) == 0 {
		return err
	}
	check := func(path string, field fieldPolicy) error {
		if field.Disposition != "managed" || field.Settability != "" || field.StructuralSource != "" {
			return nil
		}
		releases := readOnlyOn(evidence, path)
		if len(releases) == 0 {
			return nil
		}
		disposition, err := declaredWritable(field.Attribute)
		if err != nil {
			return fmt.Errorf("%s.%s attribute: %w", surface, path, err)
		}
		if disposition == "" {
			return nil
		}
		return fmt.Errorf("%s.%s is declared %s, but go-unifi lists it read-only on %s; "+
			"mark it \"settability\": \"derived\"", surface, path, disposition, strings.Join(releases, ", "))
	}
	var walk func(fields []fieldPolicy, observed []bootstrapField, prefix string) error
	walk = func(fields []fieldPolicy, observed []bootstrapField, prefix string) error {
		for _, field := range fields {
			structural, found := structuralMemberField(observed, field.StructuralName)
			if field.StructuralName == "" || !found {
				continue
			}
			path := field.StructuralName
			if prefix != "" {
				path = prefix + "." + field.StructuralName
			}
			if err := check(path, field); err != nil {
				return err
			}
			child := path
			if structural.Type == structuralObjectArray {
				child += "[]"
			}
			if err := walk(field.Fields, structural.Fields, child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(rules.Fields, source.Resource.Fields, ""); err != nil {
		return err
	}
	for _, grouping := range rules.Groupings {
		for _, member := range grouping.Members {
			if member.StructuralName == "" {
				continue
			}
			if err := check(member.StructuralName, fieldPolicy{
				StructuralName:   member.StructuralName,
				StructuralSource: member.StructuralSource,
				Disposition:      member.Disposition,
				Attribute:        member.Attribute,
				Settability:      member.Settability,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// declaredWritable returns the disposition an attribute body hand-declares
// when it takes configuration, or "" when it is Computed-only or declares
// none.
func declaredWritable(attribute json.RawMessage) (string, error) {
	body := map[string]json.RawMessage{}
	if len(attribute) > 0 {
		if err := json.Unmarshal(attribute, &body); err != nil {
			return "", err
		}
	}
	var disposition string
	if raw, present := body["computed_optional_required"]; present {
		if err := json.Unmarshal(raw, &disposition); err != nil {
			return "", fmt.Errorf("computed_optional_required: %w", err)
		}
	}
	if disposition == "computed" {
		return "", nil
	}
	return disposition, nil
}

// refuseWritableRefused refuses a settings section member the policy
// hand-declares writable although go-unifi measured the controller refusing
// a write of it on a serving release: every apply that named it would fail.
// Mark it derived and the compiler serves it Computed-only, quoting the
// verdict.
func refuseWritableRefused(behavior []byte, kind SurfaceKind, surface string, source bootstrap, rules policy) error {
	if kind != ManagedResource || len(source.Companions) == 0 {
		return nil
	}
	releases, err := decodeBehaviorReleases(behavior)
	if err != nil {
		return err
	}
	owners := omissionOwners(source)
	serving := servingReleases(releases, source)
	for _, grouping := range rules.Groupings {
		for _, member := range grouping.Members {
			if member.StructuralName == "" || member.StructuralSource == "" ||
				member.Disposition != "managed" || member.Settability != "" {
				continue
			}
			owner, known := owners[member.StructuralSource]
			if !known {
				continue
			}
			refused, verdicts := refusedOn(sectionSettabilityEvidence(serving, owner.key), member.StructuralName)
			if len(refused) == 0 {
				continue
			}
			disposition, err := declaredWritable(member.Attribute)
			if err != nil {
				return fmt.Errorf("%s.%s.%s attribute: %w", surface, grouping.TerraformName, member.TerraformName, err)
			}
			if disposition == "" {
				continue
			}
			return fmt.Errorf("%s.%s.%s is declared %s, but go-unifi measured the controller refusing a "+
				"write of it on %s (%s); mark it \"settability\": \"derived\"",
				surface, grouping.TerraformName, member.TerraformName, disposition,
				strings.Join(refused, ", "), strings.Join(verdicts, "; "))
		}
	}
	return nil
}
