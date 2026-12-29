package providercompiler

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"oddparts.dev/go-unifi/meta"
)

// The reasons an omitted field can carry, each drawn from something go-unifi
// publishes. Listed in the order deriveOmissionReason tries them: the first
// that holds wins, so a field is described by its strongest fact.
const (
	// reasonEnvelope: the field is the record's envelope rather than the
	// resource's own content: the SDK promotes it from an embedded struct
	// shared by every type of its kind (settings.BaseSetting, named in
	// Detail), or its wire contract marks it an envelope field.
	reasonEnvelope = "envelope"
	// reasonAbsentOnRelease: unifi.FieldLifecycle says a served release does
	// not define the field. Releases names which.
	reasonAbsentOnRelease = "absent_on_release"
	// reasonDiscarded: the behaviour artifact's discarded family, a field the
	// controller accepts on create and does not store.
	reasonDiscarded = "discarded"
	// reasonOwnedByPreference: the behaviour artifact's ownership family, a
	// field the controller manages itself while the preference named in
	// Detail is set.
	reasonOwnedByPreference = "owned_by_preference"
	// reasonStoredOnNoBranch: the applicability sweep tried the field on
	// every branch of the object and no branch stored it.
	reasonStoredOnNoBranch = "stored_on_no_branch"
	// reasonRefusedOnEveryBranch: every branch that tried the field refused
	// the create.
	reasonRefusedOnEveryBranch = "refused_on_every_branch"
	// reasonStoredOnSomeBranches: only the branches in Branches store the
	// field, by a sweep or by the controller's own per-branch classes, so it
	// belongs to those kinds of object (network purposes).
	reasonStoredOnSomeBranches = "stored_on_some_branches"
	// reasonControllerPopulates: on the branches in Branches the controller
	// fills the field in itself on a fresh object.
	reasonControllerPopulates = "controller_populates"
	// reasonReadOnly (derive_settability.go) sits here in the order: go-unifi's
	// ReadOnly lists the field, so the controller keeps its own value.
	//
	// reasonUnmeasured: go-unifi publishes no fact that explains the
	// omission. Reported, never dropped: it is the gap left to measure.
	reasonUnmeasured = "unmeasured"
	// reasonBelongsUnmeasured replaces reasonUnmeasured on a surface whose
	// lead struct is the polymorphic Network: one networkconf type carries
	// every network purpose, and nothing go-unifi publishes says the field
	// belongs to the kind of network the surface projects. The gap there is
	// applicability, not only behaviour. reasonBelongsUISends takes its
	// place where the controller's UI says the field does belong.
	reasonBelongsUnmeasured = "belongs: unmeasured"
)

// polymorphicNetworkStruct is the SDK type every networkconf surface (network,
// wan, vpn_client, vpn_server, site_to_site_vpn) projects.
const polymorphicNetworkStruct = "Network"

// omittedMapping is one omitted field's row in the mapping report.
type omittedMapping struct {
	StructuralName string `json:"structural_name"`
	Reason         string `json:"reason"`
	// Releases names the served releases the reason holds on. Empty means
	// every release that serves the type; absent_on_release always names
	// its releases, since that is the whole of its statement.
	Releases []string `json:"releases,omitempty"`
	// Detail is the embedded struct for envelope, the preference field for
	// owned_by_preference, and the controller's verdict for
	// refused_when_written.
	Detail string `json:"detail,omitempty"`
	// Branches lists the object branches a branch reason is about, the union
	// across the releases it holds on: the wider set is the more cautious
	// claim about which kinds of object a field belongs to.
	Branches []string `json:"branches,omitempty"`
	// Targets and ManagedBy carry a one_writer reason: the values a write
	// would also change that another surface writes, and the attributes
	// writing them.
	Targets   []string `json:"targets,omitempty"`
	ManagedBy []string `json:"managed_by,omitempty"`
}

// omissionOwners indexes the surface's structs by the qualifier a policy
// names them with: "" for the lead, the Go type name for a companion.
func omissionOwners(source projection) map[string]meta.ResourceMeta {
	owners := map[string]meta.ResourceMeta{"": source.Lead}
	for _, companion := range source.Companions {
		owners[companion.GoType] = companion
	}
	return owners
}

// deriveOmissionReasons gives every omitted structural name a reason. Each
// name is qualified as the mapping report qualifies it: bare or dotted for the
// lead struct, Struct.path for a companion. branch is the policy's surface
// branch, empty when it declares none. The rows come back sorted by name.
func deriveOmissionReasons(
	names []string,
	source projection,
	branch map[string]string,
	releases []behaviorRelease,
) ([]omittedMapping, error) {
	owners := omissionOwners(source)
	rows := make([]omittedMapping, 0, len(names))
	for _, name := range names {
		qualifier, path := "", name
		if before, after, found := strings.Cut(name, "."); found {
			if _, companion := owners[before]; companion && before != "" {
				qualifier, path = before, after
			}
		}
		row := deriveOmissionReason(owners[qualifier], path, releases)
		if row.Reason == reasonUnmeasured && qualifier == "" {
			belongs, ok, err := belongsByUI(owners[qualifier], branch, path, releases)
			if err != nil {
				return nil, err
			}
			switch {
			case ok:
				row = belongs
			case source.Lead.GoType == polymorphicNetworkStruct:
				row.Reason = reasonBelongsUnmeasured
			}
		}
		row.StructuralName = name
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].StructuralName < rows[j].StructuralName })
	return rows, nil
}

// omissionReasonCounts tallies rows by reason for the report's summary.
func omissionReasonCounts(rows []omittedMapping) map[string]int {
	if len(rows) == 0 {
		return nil
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.Reason]++
	}
	return counts
}

// releaseFact is one per-release fact kind: whether it holds for the field on
// that release, and what it names when it does.
type releaseFact struct {
	reason string
	holds  func(facts behaviorFacts, key, path string) (detail string, branches []string, ok bool)
}

// releaseFacts are the facts that can differ between releases, in the order
// they are preferred.
var releaseFacts = []releaseFact{
	{reasonDiscarded, discardedOn},
	{reasonOwnedByPreference, ownedOn},
	{reasonReadOnly, readOnlyFactOn},
	{reasonStoredOnNoBranch, storedOnNoBranchOn},
	{reasonRefusedOnEveryBranch, refusedOnEveryBranchOn},
	{reasonStoredOnSomeBranches, storedOnSomeBranchesOn},
	{reasonControllerPopulates, controllerPopulatesOn},
}

// deriveOmissionReason finds the reason for one omitted field of owner at its
// dotted wire path.
//
// A reason has to hold on every release that serves the type, so one fact can
// be stated for whichever release the provider talks to. The structural facts
// (envelope, lifecycle) are release-indexed by construction. A behaviour fact
// that holds on every serving release is preferred over one that holds on only
// some; failing both, the first fact that holds anywhere is given with its
// releases named, and a field no fact explains is unmeasured. A release that
// does not publish a fact family at all simply never holds it.
func deriveOmissionReason(owner meta.ResourceMeta, path string, releases []behaviorRelease) omittedMapping {
	field, observed := structuralFieldAt(owner.Fields, path)
	if observed && (field.Embedded != "" || field.Envelope) {
		return omittedMapping{Reason: reasonEnvelope, Detail: field.Embedded}
	}
	serving := servingOwnerReleases(owner, releases)
	if observed {
		var absent []string
		for _, release := range serving {
			if !servedOn(field.Since, field.Until, release.release) {
				absent = append(absent, release.release)
			}
		}
		if len(absent) > 0 {
			return omittedMapping{Reason: reasonAbsentOnRelease, Releases: absent}
		}
	}

	var partial *omittedMapping
	for _, fact := range releaseFacts {
		var holdsOn, details, branches []string
		for _, release := range serving {
			detail, named, ok := fact.holds(release.facts, owner.Name, path)
			if !ok {
				continue
			}
			holdsOn = append(holdsOn, release.release)
			if detail != "" && !slices.Contains(details, detail) {
				details = append(details, detail)
			}
			for _, branch := range named {
				if !slices.Contains(branches, branch) {
					branches = append(branches, branch)
				}
			}
		}
		if len(holdsOn) == 0 {
			continue
		}
		sort.Strings(details)
		sort.Strings(branches)
		row := omittedMapping{Reason: fact.reason, Detail: strings.Join(details, ", "), Branches: branches}
		if len(holdsOn) == len(serving) {
			return row
		}
		if partial == nil {
			row.Releases = holdsOn
			partial = &row
		}
	}
	if partial != nil {
		return *partial
	}
	return omittedMapping{Reason: reasonUnmeasured}
}

// servingOwnerReleases drops the releases that do not serve owner's type:
// those its own lifecycle excludes, and those whose writes record it as no
// longer served. Facts from a release that lacks the type say nothing about
// its fields.
func servingOwnerReleases(owner meta.ResourceMeta, releases []behaviorRelease) []behaviorRelease {
	serving := make([]behaviorRelease, 0, len(releases))
	for _, release := range releases {
		if !servedOn(owner.Since, owner.Until, release.release) {
			continue
		}
		if release.facts.Writes[owner.Name].NotServed != "" {
			continue
		}
		serving = append(serving, release)
	}
	return serving
}

// structuralFieldAt resolves a dotted wire path through the observed fields.
func structuralFieldAt(fields []meta.FieldMeta, path string) (meta.FieldMeta, bool) {
	var field meta.FieldMeta
	for segment := range strings.SplitSeq(path, ".") {
		found, ok := structuralMemberField(fields, segment)
		if !ok {
			return meta.FieldMeta{}, false
		}
		field, fields = found, found.Fields
	}
	return field, true
}

// servedOn reports whether release lies in [since, until), an empty bound
// reaching that end.
func servedOn(since, until, release string) bool {
	return (since == "" || compareReleases(release, since) >= 0) &&
		(until == "" || compareReleases(release, until) < 0)
}

// compareReleases orders two dotted numeric controller versions (10.6.109,
// 11.0.104). A non-numeric segment compares as text, which keeps the order
// total without pretending to understand it.
func compareReleases(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(left), len(right)) {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		ln, lerr := strconv.Atoi(l)
		rn, rerr := strconv.Atoi(r)
		switch {
		case lerr == nil && rerr == nil && ln != rn:
			if ln < rn {
				return -1
			}
			return 1
		case (lerr != nil || rerr != nil) && l != r:
			return strings.Compare(l, r)
		}
	}
	return 0
}

func readOnlyFactOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	return "", nil, slices.Contains(facts.ReadOnly[key], path)
}

func discardedOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	return "", nil, slices.Contains(facts.Discarded[key], path)
}

// ownedOn finds the preference that owns path. A preference at a dotted path
// owns its siblings: dns_verification.setting_preference owns
// dns_verification.domain.
func ownedOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	preferences := facts.Ownership[key]
	names := make([]string, 0, len(preferences))
	for name := range preferences {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, preference := range names {
		prefix := ""
		if cut := strings.LastIndex(preference, "."); cut >= 0 {
			prefix = preference[:cut+1]
		}
		for _, owned := range preferences[preference] {
			if prefix+owned == path {
				return preference, nil, true
			}
		}
	}
	return "", nil, false
}

func storedOnNoBranchOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	stored, tried := facts.Writes[key].AppliesWhen[path]
	return "", nil, tried && len(stored) == 0
}

// refusedOnEveryBranchOn holds for a field every branch that tried it
// refused. Such a field is absent from applies_when.
func refusedOnEveryBranchOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	return "", nil, slices.Contains(facts.Writes[key].RefusedEverywhere, path)
}

func storedOnSomeBranchesOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	writes := facts.Writes[key]
	stored, tried := writes.AppliesWhen[path]
	if !tried || len(stored) == 0 || len(stored) >= len(writes.Branches) {
		return "", nil, false
	}
	return "", stored, true
}

func controllerPopulatesOn(facts behaviorFacts, key, path string) (string, []string, bool) {
	var branches []string
	for branch, fields := range facts.Writes[key].ControllerPopulates {
		if slices.Contains(fields, path) {
			branches = append(branches, branch)
		}
	}
	return "", branches, len(branches) > 0
}

// omittedStructuralNames lists every omitted field the report must give a
// reason for: the omitted rows (top-level fields, grouping and flattening
// members), plus members a policy omits inside an exposed object, which
// carry no row of their own. Qualified the way the rows are.
func omittedStructuralNames(rows []mappingField, rules policy) []string {
	var names []string
	for _, row := range rows {
		if row.Disposition == "omitted" && row.StructuralName != "" {
			names = append(names, row.StructuralName)
		}
	}
	var nested func(source, prefix string, members []fieldPolicy)
	nested = func(source, prefix string, members []fieldPolicy) {
		for _, member := range members {
			if member.StructuralName == "" {
				continue
			}
			path := prefix + "." + member.StructuralName
			if member.Disposition == "omitted" {
				names = append(names, qualifyField(source, path))
				continue
			}
			nested(source, path, member.Fields)
		}
	}
	for _, field := range rules.Fields {
		if field.StructuralName != "" && field.Disposition != "omitted" {
			nested(field.StructuralSource, field.StructuralName, field.Fields)
		}
	}
	for _, grouping := range rules.Groupings {
		for _, member := range grouping.Members {
			if member.StructuralName != "" && member.Disposition != "omitted" {
				nested(member.StructuralSource, member.StructuralName, member.Fields)
			}
		}
	}
	return names
}
