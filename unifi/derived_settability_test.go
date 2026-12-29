package unifi

// A policy field marked "settability": "derived" is Optional+Computed only
// where go-unifi publishes evidence that the controller takes a written
// value, on every release that serves the type; otherwise it is
// Computed-only. The compiler applies that rule. This checks the served
// schema against it from the other end, reading the evidence from the SDK's
// own Go tables (unifi.BehaviorByRelease) rather than the JSON artifact the
// compiler reads, so the two cannot agree by sharing a mistake. The one
// exception is stored_when_written, which the Go tables do not carry: a
// settings section member's refusals are read from the artifact copy.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
)

// derivedSettabilityFields pins every field whose settability is derived,
// per resource, as the policy's dotted structural path. A field that loses
// its marker (and so its check) or gains one without being listed here
// fails, so the set this guard covers is a reviewed decision.
var derivedSettabilityFields = map[string][]string{
	"unifi_ap_group": {"external_id"},
	"unifi_bgp": {
		"device_mac", "error", "last_error", "redistribute_to_sd_wan", "redistribute_to_sd_wan_type",
	},
	"unifi_content_filtering": {
		"cloud_template", "cloud_template.allow_overrides", "cloud_template.config_id",
		"cloud_template.detached", "cloud_template.orchestration_id", "cloud_template.order",
		"cloud_template.organization_id", "cloud_template.revision_id", "cloud_template.template_id",
		"schedule.date", "schedule.date_end", "schedule.date_start", "schedule.repeat_on_days",
		"schedule.time_all_day", "schedule.time_range_end", "schedule.time_range_start",
	},
	"unifi_dns_record": {
		"cloud_template", "cloud_template.allow_overrides", "cloud_template.config_id",
		"cloud_template.detached", "cloud_template.orchestration_id", "cloud_template.order",
		"cloud_template.organization_id", "cloud_template.revision_id", "cloud_template.template_id",
	},
	"unifi_firewall_policy": {
		"cloud_template", "cloud_template.allow_overrides", "cloud_template.config_id",
		"cloud_template.detached", "cloud_template.orchestration_id", "cloud_template.order",
		"cloud_template.organization_id", "cloud_template.revision_id", "cloud_template.template_id",
		"destination.iid", "destination.match_opposite_iid", "destination.regions",
		"destination.web_group_id", "destination.web_matching_type",
		"hits", "last_hit", "match_ip_sec_type", "origin_id", "origin_type",
		"source.iid", "source.mac", "source.mac_group_id", "source.macs", "source.match_opposite_iid",
		"source.radius_user_ids", "source.regions", "source.ulp_user_group_ids", "source.ulp_user_ids",
		"source.wireguard_user_ids",
	},
	"unifi_firewall_zone": {
		"cloud_template", "cloud_template.allow_overrides", "cloud_template.config_id",
		"cloud_template.detached", "cloud_template.orchestration_id", "cloud_template.order",
		"cloud_template.organization_id", "cloud_template.revision_id", "cloud_template.template_id",
	},
	"unifi_global_config_network": {
		"default_security_posture", "flood_unknown_multicast_for_network_ids", "igmp_fastleave_for_network_ids",
		"igmp_snooping_for", "igmp_snooping_for_network_ids", "mdns_enabled_for", "mdns_enabled_for_network_ids",
	},
	"unifi_nat": {"destination_filter.address_matching_type", "source_filter.address_matching_type"},
	"unifi_ospf_router": {
		"device_mac", "interfaces.md5_authentication_keys", "interfaces.md5_authentication_keys.id",
		"interfaces.md5_authentication_keys.key", "interfaces.plain_text_authentication_key",
		"redistribute_bgp_routes_metric_type",
	},
	"unifi_setting": {"global_network.default_security_posture"},
	"unifi_port_profile": {
		"dot1x_identity_scope", "dot1x_identity_ulp_user_group_ids", "dot1x_identity_ulp_user_ids",
	},
	"unifi_traffic_route": {
		"cloud_template", "cloud_template.allow_overrides", "cloud_template.config_id",
		"cloud_template.detached", "cloud_template.orchestration_id", "cloud_template.order",
		"cloud_template.organization_id", "cloud_template.revision_id", "cloud_template.template_id",
		"hidden_id", "origin_id", "origin_type", "predefined",
	},
	"unifi_vpn_client":     {"mss_clamp_ipv6", "wireguard_public_key"},
	"unifi_wireguard_peer": {"interface_ipv6", "legacy_id", "preshared_key", "ulp_user_id"},
}

// settabilityPolicyField is the slice of a policy field this check reads.
type settabilityPolicyField struct {
	StructuralName string                   `json:"structural_name"`
	TerraformName  string                   `json:"terraform_name"`
	Disposition    string                   `json:"disposition"`
	Settability    string                   `json:"settability"`
	Fields         []settabilityPolicyField `json:"fields"`
}

// derivedField is one derived field, located in the policy, the artifact's
// path space and the served schema.
type derivedField struct {
	policyPath   string // source.mac, interfaces.md5_authentication_keys
	artifactPath string // source.mac, interfaces[].md5_authentication_keys
	schemaPath   string // the snapshot's dotted Terraform path
	// underReadOnly is set when an enclosing derived object is Computed-only:
	// the member is then Computed-only whatever its own evidence says.
	underReadOnly bool
	// parentWritten is set for a member of an object the provider writes
	// whole; a Computed-only member there must carry its prior value.
	parentWritten bool
	topLevel      bool
	// inList is set for a member of a list element. Terraform pairs list
	// elements with prior state by position, so such a member must not plan
	// its prior value: the descriptor carries it by key instead.
	inList bool
}

// settabilityEvidenceOn reports whether one release publishes evidence that
// the controller takes a written value for path on the SDK type.
func settabilityEvidenceOn(release ui.ReleaseBehavior, sdkType, path string) bool {
	// An accepted spelling counts only if it reads back as a value: one read
	// back as nothing would plan a value and apply a null.
	for _, readBack := range release.FieldEnums[sdkType][path].Accepted {
		if readBack != "" && readBack != "<nil>" {
			return true
		}
	}
	if _, ok := release.FieldRanges[sdkType][path]; ok {
		return true
	}
	if _, ok := release.ValueVerdicts[sdkType][path]; ok {
		return true
	}
	if slices.Contains(release.AbsentWhenUnset[sdkType], path) ||
		slices.Contains(release.RequiredOnCreate[sdkType], path) {
		return true
	}
	for _, fields := range release.RequiredOnCreateWhen[sdkType] {
		if slices.Contains(fields, path) {
			return true
		}
	}
	return false
}

// readOnlyOnAnyRelease reports whether a release serving the type lists path
// in ReadOnly, which outranks any write evidence.
func readOnlyOnAnyRelease(releases []ui.ReleaseBehavior, sdkType, path string) bool {
	for _, release := range releases {
		if release.NotServed[sdkType] == "" && slices.Contains(release.ReadOnly[sdkType], path) {
			return true
		}
	}
	return false
}

// settableOnEveryRelease applies the stricter-release rule: evidence on every
// release serving the type, at least one such release, and none listing the
// field read-only.
func settableOnEveryRelease(releases []ui.ReleaseBehavior, sdkType, path string) bool {
	if readOnlyOnAnyRelease(releases, sdkType, path) {
		return false
	}
	serving := 0
	for _, release := range releases {
		if release.NotServed[sdkType] != "" {
			continue
		}
		serving++
		if !settabilityEvidenceOn(release, sdkType, path) {
			return false
		}
	}
	return serving > 0
}

// settabilityFinding compares one derived field's served disposition against
// what the evidence gives it. Empty when they agree.
func settabilityFinding(resource string, field derivedField, settable bool, fact schemaSnapshotFact) string {
	want := settable && !field.underReadOnly
	switch {
	case fact.Required:
		return fmt.Sprintf("%s.%s is Required; a derived field is never required", resource, field.schemaPath)
	case !fact.Computed:
		return fmt.Sprintf("%s.%s is not Computed", resource, field.schemaPath)
	case want && !fact.Optional:
		return fmt.Sprintf("%s.%s is Computed-only, but go-unifi publishes write evidence for %s on every "+
			"served release", resource, field.schemaPath, field.artifactPath)
	case !want && fact.Optional:
		return fmt.Sprintf("%s.%s is Optional, but go-unifi publishes no write evidence for %s on every "+
			"served release", resource, field.schemaPath, field.artifactPath)
	}
	keepsPrior := false
	for _, modifier := range fact.PlanModifiers {
		if strings.Contains(modifier, "useNonNullStateForUnknown") {
			keepsPrior = true
		}
	}
	if !want && field.inList && keepsPrior {
		return fmt.Sprintf("%s.%s is a Computed-only member of a list element that plans its prior value; "+
			"Terraform pairs list elements by position, so a reorder would move it to another element",
			resource, field.schemaPath)
	}
	if !want && field.parentWritten && !field.inList && !field.underReadOnly && !keepsPrior {
		return fmt.Sprintf("%s.%s is a Computed-only member of an object written whole, but plans no prior "+
			"value; an update would send it as zero", resource, field.schemaPath)
	}
	if !want && !field.description(fact) {
		return fmt.Sprintf("%s.%s is Computed-only, but its description does not say why", resource, field.schemaPath)
	}
	return ""
}

// description reports whether a Computed-only field's description carries the
// read-only note. Only the outermost Computed-only attribute carries it.
func (f derivedField) description(fact schemaSnapshotFact) bool {
	return f.underReadOnly || strings.Contains(fact.Description, "go-unifi has not measured") ||
		strings.Contains(fact.Description, "go-unifi records that the controller does not take a written value") ||
		strings.Contains(fact.Description, "Read-only: writing it also changes")
}

// oneWriterFinding checks a field held read-only as a second writer from the
// other end: it would otherwise be settable, and every attribute named as
// the value's writer is one the provider serves settable.
func oneWriterFinding(snapshot providerSchemaSnapshot, resource, sdkType, path string, targets, managedBy []string) string {
	if !settableOnEveryRelease(ui.BehaviorByRelease, sdkType, path) {
		return fmt.Sprintf("%s.%s is reported one_writer, but go-unifi publishes no write evidence for it; "+
			"it would be read-only anyway", resource, path)
	}
	if len(targets) == 0 || len(managedBy) == 0 {
		return fmt.Sprintf("%s.%s is reported one_writer but names no value or writer", resource, path)
	}
	for _, writer := range managedBy {
		other, attribute, _ := strings.Cut(writer, ".")
		fact := snapshot.Resources[other].Attributes[attribute]
		if !fact.Optional && !fact.Required {
			return fmt.Sprintf("%s.%s is read-only because %s writes the same value, but the provider does "+
				"not serve %s settable", resource, path, writer, writer)
		}
	}
	return ""
}

// collectDerivedFields walks a policy's fields, joining each derived one to
// its artifact and schema paths. nested says whether a level sits inside a
// list (its members are addressed through "[]").
func collectDerivedFields(
	t *testing.T,
	resource string,
	fields []settabilityPolicyField,
	facts map[string]schemaSnapshotFact,
	policyPrefix, artifactPrefix, schemaPrefix string,
	underReadOnly, parentWritten bool,
	out *[]derivedField,
	settable func(path string) bool,
) {
	t.Helper()
	for _, field := range fields {
		if field.StructuralName == "" || field.Disposition == "omitted" {
			continue
		}
		join := func(prefix, name string) string {
			if prefix == "" {
				return name
			}
			return prefix + "." + name
		}
		entry := derivedField{
			policyPath:    join(policyPrefix, field.StructuralName),
			artifactPath:  join(artifactPrefix, field.StructuralName),
			schemaPath:    join(schemaPrefix, field.TerraformName),
			underReadOnly: underReadOnly,
			parentWritten: parentWritten,
			topLevel:      policyPrefix == "",
			inList:        strings.Contains(artifactPrefix, "[]"),
		}
		fact, served := facts[entry.schemaPath]
		if !served {
			t.Errorf("%s: policy field %s maps to %s, which the schema snapshot does not serve",
				resource, entry.policyPath, entry.schemaPath)
			continue
		}
		readOnly := underReadOnly
		written := parentWritten || entry.topLevel
		if field.Settability != "" {
			*out = append(*out, entry)
			if !underReadOnly && !settable(entry.artifactPath) {
				readOnly = true
			}
		}
		if fact.Computed && !fact.Optional && !fact.Required {
			// A Computed-only object is never written, so its members are not
			// carried by a write either.
			written = false
		}
		childArtifact := entry.artifactPath
		if fact.NestingMode == "list" || fact.NestingMode == "set" {
			childArtifact += "[]"
		}
		collectDerivedFields(t, resource, field.Fields, facts, entry.policyPath, childArtifact,
			entry.schemaPath, readOnly, written, out, settable)
	}
}

// TestDerivedSettabilityFollowsTheEvidence holds every derived field to the
// rule, and the set of derived fields to the reviewed list above.
func TestDerivedSettabilityFollowsTheEvidence(t *testing.T) {
	if len(ui.BehaviorByRelease) == 0 {
		t.Fatal("the SDK publishes no release behaviour; every check below would pass vacuously")
	}
	snapshot := loadCommittedSchemaSnapshot(t)
	descriptors := loadDescriptors(t)
	policies, err := filepath.Glob(filepath.Join("..", "provider-codegen", "policy", "*.json"))
	if err != nil || len(policies) == 0 {
		t.Fatalf("no policies found (%v)", err)
	}

	found := map[string][]string{}
	checked := 0
	for _, policyPath := range policies {
		raw, err := os.ReadFile(policyPath)
		if err != nil {
			t.Fatal(err)
		}
		var policy struct {
			SurfaceKind string                   `json:"surface_kind"`
			Resource    string                   `json:"resource"`
			Fields      []settabilityPolicyField `json:"fields"`
			Groupings   []settabilityGrouping    `json:"groupings"`
		}
		if err := json.Unmarshal(raw, &policy); err != nil {
			t.Fatalf("parse %s: %v", policyPath, err)
		}
		prefix := strings.TrimSuffix(filepath.Base(policyPath), ".json")
		if !strings.Contains(string(raw), `"settability"`) {
			continue
		}
		if policy.SurfaceKind != "managed_resource" {
			t.Errorf("%s derives settability on a %s, which writes nothing", prefix, policy.SurfaceKind)
			continue
		}
		report, err := os.ReadFile(filepath.Join("..", "provider-codegen", "generated", prefix+".mapping.json"))
		if err != nil {
			t.Fatal(err)
		}
		var mapping struct {
			SDKStruct    string `json:"sdk_struct"`
			ComputedOnly []struct {
				StructuralName string   `json:"structural_name"`
				Reason         string   `json:"reason"`
				Detail         string   `json:"detail"`
				Targets        []string `json:"targets"`
				ManagedBy      []string `json:"managed_by"`
			} `json:"computed_only"`
		}
		if err := json.Unmarshal(report, &mapping); err != nil {
			t.Fatal(err)
		}
		served, ok := snapshot.Resources[policy.Resource]
		if !ok {
			t.Errorf("%s is not served in the schema snapshot", policy.Resource)
			continue
		}
		// The pinned SDK's Go tables do not carry mirrors or side_effects, so
		// a field the one-writer rule holds read-only is taken from the
		// report and checked below against the attributes it names.
		secondWriter := map[string]bool{}
		for _, row := range mapping.ComputedOnly {
			if row.Reason == "one_writer" {
				secondWriter[row.StructuralName] = true
			}
		}
		settable := func(path string) bool {
			return !secondWriter[path] && settableOnEveryRelease(ui.BehaviorByRelease, mapping.SDKStruct, path)
		}
		var fields []derivedField
		collectDerivedFields(t, policy.Resource, policy.Fields, served.Attributes, "", "", "", false, false,
			&fields, settable)
		for _, field := range fields {
			found[policy.Resource] = append(found[policy.Resource], field.policyPath)
			checked++
			if finding := settabilityFinding(policy.Resource, field, settable(field.artifactPath),
				served.Attributes[field.schemaPath]); finding != "" {
				t.Error(finding)
			}
		}

		// A settings section member is decided against its own struct and
		// checked here; the rows left over are the lead struct's.
		leadRows := map[string]string{}
		for _, row := range mapping.ComputedOnly {
			leadRows[row.StructuralName] = row.Reason + "\x00" + row.Detail
		}
		for _, member := range derivedSectionMembers(t, policy.Resource, policy.Groupings) {
			found[policy.Resource] = append(found[policy.Resource], member.grouping+"."+member.StructuralName)
			checked++
			for _, finding := range sectionMemberFindings(t, policy.Resource, member, served.Attributes,
				leadRows, descriptors) {
				t.Error(finding)
			}
			delete(leadRows, member.StructuralSource+"."+member.StructuralName)
		}

		// A top-level Computed-only attribute is never sent: its descriptor
		// field must be read-only.
		desc, hasDescriptor := descriptors[strings.TrimPrefix(policy.Resource, "unifi_")]
		for _, row := range mapping.ComputedOnly {
			if _, lead := leadRows[row.StructuralName]; !lead {
				continue
			}
			if !hasDescriptor {
				t.Errorf("%s has no parsed descriptor", policy.Resource)
				break
			}
			want := "settability unmeasured"
			switch {
			case readOnlyOnAnyRelease(ui.BehaviorByRelease, mapping.SDKStruct, row.StructuralName):
				want = "read_only"
			case row.Reason == "one_writer":
				want = "one_writer"
				if finding := oneWriterFinding(snapshot, policy.Resource, mapping.SDKStruct, row.StructuralName,
					row.Targets, row.ManagedBy); finding != "" {
					t.Error(finding)
				}
			}
			if row.Reason != want {
				t.Errorf("%s computed_only %s carries reason %q, want %q", prefix, row.StructuralName, row.Reason, want)
			}
			if strings.Contains(row.StructuralName, ".") {
				continue
			}
			var readOnly, present bool
			for _, f := range desc.Fields {
				if f.Wire == row.StructuralName {
					present = true
					readOnly = f.Wrapper == "ReadOnly"
				}
			}
			if !present || !readOnly {
				t.Errorf("%s: Computed-only %s is not a ReadOnly descriptor field (present %v)",
					policy.Resource, row.StructuralName, present)
			}
		}
	}

	for resource := range found {
		sort.Strings(found[resource])
	}
	for resource, want := range derivedSettabilityFields {
		sorted := append([]string(nil), want...)
		sort.Strings(sorted)
		if !slices.Equal(found[resource], sorted) {
			t.Errorf("%s derives settability for %v, want %v", resource, found[resource], sorted)
		}
	}
	for resource := range found {
		if _, ok := derivedSettabilityFields[resource]; !ok {
			t.Errorf("%s derives settability for %v, which derivedSettabilityFields does not list",
				resource, found[resource])
		}
	}
	if checked == 0 {
		t.Fatal("no derived field was checked; the policy walk is broken and everything passed vacuously")
	}
	t.Logf("checked %d derived fields across %d resources", checked, len(found))
}

// settabilityGrouping is the slice of a policy grouping this check reads.
type settabilityGrouping struct {
	TerraformName string `json:"terraform_name"`
	Members       []struct {
		StructuralName   string `json:"structural_name"`
		StructuralSource string `json:"structural_source"`
		TerraformName    string `json:"terraform_name"`
		Settability      string `json:"settability"`
	} `json:"members"`
}

// sectionMember is one derived member of a settings section. sdkType is its
// struct's name in go-unifi's tables, from the bootstrap.
type sectionMember struct {
	grouping, terraformName, sdkType string
	StructuralName, StructuralSource string
}

func derivedSectionMembers(t *testing.T, resource string, groupings []settabilityGrouping) []sectionMember {
	t.Helper()
	var out []sectionMember
	var schemaResources map[string]string
	for _, grouping := range groupings {
		for _, member := range grouping.Members {
			if member.Settability == "" || member.StructuralSource == "" {
				continue
			}
			if schemaResources == nil {
				schemaResources = companionSchemaResources(t, resource)
			}
			sdkType, ok := schemaResources[member.StructuralSource]
			if !ok {
				t.Fatalf("%s.%s.%s names struct %s, which no bootstrap for %s carries",
					resource, grouping.TerraformName, member.TerraformName, member.StructuralSource, resource)
			}
			out = append(out, sectionMember{
				grouping: grouping.TerraformName, terraformName: member.TerraformName, sdkType: sdkType,
				StructuralName: member.StructuralName, StructuralSource: member.StructuralSource,
			})
		}
	}
	return out
}

// companionSchemaResources maps each companion struct of resource's
// bootstrap to its name in go-unifi's tables.
func companionSchemaResources(t *testing.T, resource string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "provider-codegen", "bootstrap", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var document struct {
			Resource struct {
				Name string `json:"name"`
			} `json:"resource"`
			Companions []struct {
				Struct         string `json:"struct"`
				SchemaResource string `json:"schema_resource"`
			} `json:"companions"`
		}
		if json.Unmarshal(raw, &document) != nil || document.Resource.Name != resource {
			continue
		}
		out := map[string]string{}
		for _, companion := range document.Companions {
			out[companion.Struct] = companion.SchemaResource
		}
		return out
	}
	t.Fatalf("no bootstrap describes %s", resource)
	return nil
}

// storedRefusals reads, per release serving sdkType, the controller's
// verdict for each wire stored_when_written records refused, from the
// committed copy of the behaviour artifact.
func storedRefusals(t *testing.T, sdkType string) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "provider-codegen", "bootstrap", "behavior.json"))
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Releases []struct {
			Behavior struct {
				Writes map[string]struct {
					NotServed         string            `json:"not_served"`
					StoredWhenWritten map[string]string `json:"stored_when_written"`
				} `json:"writes"`
			} `json:"behavior"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Releases) == 0 {
		t.Fatal("the behaviour artifact carries no releases")
	}
	refusals := map[string][]string{}
	for _, release := range document.Releases {
		writes := release.Behavior.Writes[sdkType]
		if writes.NotServed != "" {
			continue
		}
		for wire, outcome := range writes.StoredWhenWritten {
			if !strings.HasPrefix(outcome, "refused ") {
				continue
			}
			verdict, _, _ := strings.Cut(outcome, " (")
			if !slices.Contains(refusals[wire], verdict) {
				refusals[wire] = append(refusals[wire], verdict)
			}
		}
	}
	return refusals
}

// sectionMemberFindings holds one derived section member to the rule: a
// write go-unifi measured refused on any serving release makes it
// Computed-only with the verdict quoted, as does missing evidence, and a
// Computed-only member's section descriptor never sends it. rows maps the
// report's computed_only names to reason and detail, NUL-joined.
func sectionMemberFindings(
	t *testing.T,
	resource string,
	member sectionMember,
	facts map[string]schemaSnapshotFact,
	rows map[string]string,
	descriptors map[string]descriptor,
) []string {
	t.Helper()
	sdkType := member.sdkType
	path := member.grouping + "." + member.terraformName
	verdicts := storedRefusals(t, sdkType)[member.StructuralName]
	settable := len(verdicts) == 0 && settableOnEveryRelease(ui.BehaviorByRelease, sdkType, member.StructuralName)

	var findings []string
	fact, served := facts[path]
	switch {
	case !served:
		return []string{fmt.Sprintf("%s.%s is derived but not served", resource, path)}
	case settable != fact.Optional:
		findings = append(findings, fmt.Sprintf("%s.%s is Optional=%v, but the evidence makes it settable=%v",
			resource, path, fact.Optional, settable))
	}
	row, listed := rows[member.StructuralSource+"."+member.StructuralName]
	switch {
	case settable && listed:
		findings = append(findings, fmt.Sprintf("%s.%s is settable but its report lists it Computed-only", resource, path))
	case len(verdicts) > 0 && row != "refused_when_written\x00"+strings.Join(verdicts, "; "):
		findings = append(findings, fmt.Sprintf("%s.%s computed_only row = %q, want refused_when_written quoting %v",
			resource, path, row, verdicts))
	case len(verdicts) > 0 && !strings.Contains(fact.Description, verdicts[0]):
		findings = append(findings, fmt.Sprintf("%s.%s description does not quote %q", resource, path, verdicts[0]))
	}
	if !settable {
		desc, ok := descriptors["setting_"+member.grouping]
		readOnly := false
		for _, field := range desc.Fields {
			if field.Wire == member.StructuralName {
				readOnly = field.Wrapper == "ReadOnly"
			}
		}
		if !ok || !readOnly {
			findings = append(findings, fmt.Sprintf("%s.%s is Computed-only but setting_%s does not wrap %s in ReadOnly",
				resource, path, member.grouping, member.StructuralName))
		}
	}
	return findings
}

// The comparison has to be shown failing in each direction, or a guard that
// never fires looks the same as one that holds.
func TestSettabilityFindingDetectsEachMismatch(t *testing.T) {
	note := "x. Read-only: go-unifi has not measured whether the controller accepts a written value."
	keep := []string{"stringplanmodifier.useNonNullStateForUnknown: ..."}
	field := derivedField{schemaPath: "f", artifactPath: "f"}
	nested := derivedField{schemaPath: "o.f", artifactPath: "o.f", parentWritten: true}
	tests := map[string]struct {
		field    derivedField
		settable bool
		fact     schemaSnapshotFact
		want     string
	}{
		"optional without evidence": {field, false, schemaSnapshotFact{Optional: true, Computed: true}, "is Optional"},
		"computed-only despite evidence": {
			field, true, schemaSnapshotFact{Computed: true, Description: note}, "is Computed-only, but",
		},
		"required": {field, true, schemaSnapshotFact{Required: true}, "is Required"},
		"nested member plans unknown": {
			nested, false, schemaSnapshotFact{Computed: true, Description: note}, "plans no prior value",
		},
		"read-only without its note": {field, false, schemaSnapshotFact{Computed: true}, "does not say why"},
		"list member plans by position": {
			derivedField{schemaPath: "l.f", artifactPath: "l[].f", parentWritten: true, inList: true},
			false,
			schemaSnapshotFact{Computed: true, Description: note, PlanModifiers: keep},
			"pairs list elements by position",
		},
		"list member plans unknown": {
			derivedField{schemaPath: "l.f", artifactPath: "l[].f", parentWritten: true, inList: true},
			false,
			schemaSnapshotFact{Computed: true, Description: note},
			"",
		},
		"settable agrees": {field, true, schemaSnapshotFact{Optional: true, Computed: true}, ""},
		"read-only agrees": {
			nested, false, schemaSnapshotFact{Computed: true, Description: note, PlanModifiers: keep}, "",
		},
		"evidence under a read-only parent": {
			derivedField{schemaPath: "o.f", artifactPath: "o.f", underReadOnly: true},
			true,
			schemaSnapshotFact{Computed: true},
			"",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := settabilityFinding("r", test.field, test.settable, test.fact)
			if test.want == "" && got != "" || test.want != "" && !strings.Contains(got, test.want) {
				t.Errorf("finding = %q, want one containing %q", got, test.want)
			}
		})
	}
}

// oneWriterFinding has to be shown firing on each check.
func TestOneWriterFindingDetectsEachMismatch(t *testing.T) {
	var sdkType, path string
	for candidateType, ranges := range ui.BehaviorByRelease[0].FieldRanges {
		for candidate := range ranges {
			// The smallest, so every run checks the same field.
			if (path == "" || candidateType+"."+candidate < sdkType+"."+path) &&
				settableOnEveryRelease(ui.BehaviorByRelease, candidateType, candidate) {
				sdkType, path = candidateType, candidate
			}
		}
	}
	if path == "" {
		t.Fatal("no field carries write evidence on every release; the checks below would pass vacuously")
	}
	snapshot := providerSchemaSnapshot{Resources: map[string]schemaSnapshotSurface{
		"unifi_network": {Attributes: map[string]schemaSnapshotFact{
			"multicast_dns": {Optional: true, Computed: true},
			"name":          {Computed: true},
		}},
	}}
	targets := []string{"Network.mdns_enabled"}
	tests := map[string]struct {
		path      string
		targets   []string
		managedBy []string
		want      string
	}{
		"agrees":                 {path, targets, []string{"unifi_network.multicast_dns"}, ""},
		"no evidence":            {"no_such_field", targets, []string{"unifi_network.multicast_dns"}, "read-only anyway"},
		"names nothing":          {path, nil, nil, "names no value or writer"},
		"writer is not settable": {path, targets, []string{"unifi_network.name"}, "does not serve unifi_network.name settable"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := oneWriterFinding(snapshot, "r", sdkType, test.path, test.targets, test.managedBy)
			if test.want == "" && got != "" || test.want != "" && !strings.Contains(got, test.want) {
				t.Errorf("finding = %q, want one containing %q", got, test.want)
			}
		})
	}
}
