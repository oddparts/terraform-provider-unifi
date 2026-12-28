package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestRunProducesDeterministicDNSArtifacts(t *testing.T) {
	outputs := []string{
		"resource_dns_record/dns_record_resource_gen.go",
		"dns_record.mapping.json",
	}
	runs := make([]map[string][]byte, 2)
	for i := range runs {
		outputDir := t.TempDir()
		var stderr bytes.Buffer
		exitCode := run([]string{
			"-bootstrap", "testdata/dns-record-v1.102.0.bootstrap.json",
			"-policy", "testdata/dns-record-v1.102.0.policy.json",
			"-artifact-prefix", "dns_record",
			"-output-dir", outputDir,
			"-schema-dir", outputDir,
		}, &stderr)
		if exitCode != 0 {
			t.Fatalf("run %d exit code = %d, stderr = %s", i+1, exitCode, stderr.String())
		}
		runs[i] = make(map[string][]byte, len(outputs))
		for _, name := range outputs {
			data, err := os.ReadFile(filepath.Join(outputDir, name))
			if err != nil {
				t.Fatal(err)
			}
			runs[i][name] = data
		}
	}
	if !reflect.DeepEqual(runs[0], runs[1]) {
		t.Fatal("compiler outputs differ across identical runs")
	}

	var mapping struct {
		Fields        []json.RawMessage `json:"fields"`
		ProviderOwned []json.RawMessage `json:"provider_owned"`
	}
	if err := json.Unmarshal(runs[0]["dns_record.mapping.json"], &mapping); err != nil {
		t.Fatal(err)
	}
	if len(mapping.Fields) != 8 || len(mapping.ProviderOwned) != 3 {
		t.Fatalf("mapping counts = %d structural, %d provider-owned; want 8 and 3", len(mapping.Fields), len(mapping.ProviderOwned))
	}
}

func TestRunRejectsMissingArguments(t *testing.T) {
	var stderr bytes.Buffer
	if exitCode := run(nil, &stderr); exitCode == 0 {
		t.Fatal("run() succeeded without required arguments")
	}
}

// A list resource's mapping report is empty by design (see
// providercompiler.Compile); run() must write no file for it rather than a
// zero-byte one.
func TestRunWritesNoMappingReportForAListResource(t *testing.T) {
	dir := t.TempDir()
	bootstrapPath := filepath.Join(dir, "bootstrap.json")
	policyPath := filepath.Join(dir, "policy.json")
	writeFile(t, bootstrapPath, `{
		"format_version": 1,
		"source": {"repository": "r", "commit": "c", "specification_sha256": "d"},
		"resource": {"name": "unifi_site", "fields": [{"name": "name", "type": "string"}]}
	}`)
	writeFile(t, policyPath, `{
		"format_version": 1,
		"surface_kind": "list_resource",
		"resource": "unifi_site",
		"source_specification_sha256": "d",
		"description": "",
		"fields": [
			{"structural_name": "name", "terraform_name": "name", "disposition": "omitted"}
		],
		"provider_owned": []
	}`)
	outputDir := t.TempDir()
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-bootstrap", bootstrapPath,
		"-policy", policyPath,
		"-artifact-prefix", "site_list",
		"-output-dir", outputDir,
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(outputDir, "site_list.mapping.json")); !os.IsNotExist(err) {
		t.Fatalf("site_list.mapping.json stat = %v, want it not to exist for a list resource", err)
	}
}

// A grouping is also how an ordinary nested attribute is declared on a
// surface with no Composite section at all, so run() writes a mapping
// report per grouping only when asked -- otherwise <artifact-prefix>_
// <grouping>.mapping.json for one surface's grouping could collide with an
// unrelated surface's own <that-name>.mapping.json.
func TestRunWritesAMappingReportPerGroupingOnlyWhenRequested(t *testing.T) {
	dir := t.TempDir()
	bootstrapPath := filepath.Join(dir, "bootstrap.json")
	policyPath := filepath.Join(dir, "policy.json")
	writeFile(t, bootstrapPath, `{
		"format_version": 1,
		"source": {"repository": "r", "commit": "c", "specification_sha256": "d"},
		"resource": {
			"name": "unifi_composite_probe",
			"fields": [
				{"name": "alpha", "type": "string"},
				{"name": "beta", "type": "string"}
			]
		}
	}`)
	writeFile(t, policyPath, `{
		"format_version": 1,
		"surface_kind": "managed_resource",
		"resource": "unifi_composite_probe",
		"source_specification_sha256": "d",
		"fields": [],
		"groupings": [
			{
				"terraform_name": "one",
				"terraform_type": "single_nested",
				"attribute": {"computed_optional_required": "optional"},
				"members": [
					{"structural_name": "alpha", "terraform_name": "alpha", "disposition": "managed",
					 "attribute": {"computed_optional_required": "optional"}}
				]
			},
			{
				"terraform_name": "two",
				"terraform_type": "single_nested",
				"attribute": {"computed_optional_required": "optional"},
				"members": [
					{"structural_name": "beta", "terraform_name": "beta", "disposition": "managed",
					 "attribute": {"computed_optional_required": "optional"}}
				]
			}
		],
		"provider_owned": []
	}`)

	requested := t.TempDir()
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-bootstrap", bootstrapPath,
		"-policy", policyPath,
		"-artifact-prefix", "composite_probe",
		"-output-dir", requested,
		"-emit-grouping-mappings",
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	for _, name := range []string{
		"composite_probe.mapping.json",
		"composite_probe_one.mapping.json",
		"composite_probe_two.mapping.json",
	} {
		if _, err := os.Stat(filepath.Join(requested, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	notRequested := t.TempDir()
	exitCode = run([]string{
		"-bootstrap", bootstrapPath,
		"-policy", policyPath,
		"-artifact-prefix", "composite_probe",
		"-output-dir", notRequested,
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() without -emit-grouping-mappings exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	for _, name := range []string{"composite_probe_one.mapping.json", "composite_probe_two.mapping.json"} {
		if _, err := os.Stat(filepath.Join(notRequested, name)); !os.IsNotExist(err) {
			t.Errorf("%s stat = %v, want it not to exist without -emit-grouping-mappings", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(notRequested, "composite_probe.mapping.json")); err != nil {
		t.Errorf("composite_probe.mapping.json: %v", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunRejectsInvalidArtifactPrefix(t *testing.T) {
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-bootstrap", "testdata/dns-record-v1.102.0.bootstrap.json",
		"-policy", "testdata/dns-record-v1.102.0.policy.json",
		"-artifact-prefix", "../dns-record",
		"-output-dir", t.TempDir(),
	}, &stderr)
	if exitCode == 0 || !bytes.Contains(stderr.Bytes(), []byte("artifact-prefix")) {
		t.Fatalf("run() exit code = %d, stderr = %q", exitCode, stderr.String())
	}
}

func TestRunRepinsAStalePolicyDigestAndCompiles(t *testing.T) {
	bootstrapPath := "testdata/dns-record-v1.102.0.bootstrap.json"
	original, err := os.ReadFile("testdata/dns-record-v1.102.0.policy.json")
	if err != nil {
		t.Fatal(err)
	}
	stale := regexp.MustCompile(`"source_specification_sha256": "([0-9a-f]{64})"`).ReplaceAll(original, []byte(`"source_specification_sha256": "`+strings.Repeat("1", 64)+`"`))
	policyPath := filepath.Join(t.TempDir(), "dns_record.json")
	writeFile(t, policyPath, string(stale))
	outputDir := t.TempDir()
	var stderr bytes.Buffer

	exitCode := run([]string{"-bootstrap", bootstrapPath, "-policy", policyPath, "-artifact-prefix", "dns_record", "-output-dir", outputDir}, &stderr)

	if exitCode != 0 {
		t.Fatalf("exit %d, stderr %s -- a stale, well-formed digest is a bump, not corruption", exitCode, stderr.String())
	}
	if !strings.Contains(stderr.String(), "re-pinned") {
		t.Errorf("stderr = %q; the re-pin must be announced", stderr.String())
	}
	repinned, err := os.ReadFile(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(repinned, original) {
		t.Errorf("policy after re-pin differs from the committed one beyond the digest:\n%s", repinned)
	}
	if _, err := os.Stat(filepath.Join(outputDir, "dns_record.mapping.json")); err != nil {
		t.Errorf("artifact not written after re-pin: %v", err)
	}
}

func TestRunRefusesACorruptPolicyDigest(t *testing.T) {
	original, err := os.ReadFile("testdata/dns-record-v1.102.0.policy.json")
	if err != nil {
		t.Fatal(err)
	}
	corrupt := regexp.MustCompile(`"source_specification_sha256": "([0-9a-f]{64})"`).ReplaceAll(original, []byte(`"source_specification_sha256": "deadbeef"`))
	policyPath := filepath.Join(t.TempDir(), "dns_record.json")
	writeFile(t, policyPath, string(corrupt))
	var stderr bytes.Buffer

	exitCode := run([]string{"-bootstrap", "testdata/dns-record-v1.102.0.bootstrap.json", "-policy", policyPath, "-artifact-prefix", "dns_record", "-output-dir", t.TempDir()}, &stderr)

	if exitCode == 0 {
		t.Fatal("a digest that is not 64 hex characters was accepted; corruption must refuse")
	}
	after, _ := os.ReadFile(policyPath)
	if !bytes.Equal(after, corrupt) {
		t.Error("the corrupt policy was rewritten; refusal must leave the file alone")
	}
}

// TestRunPrintsCompilerNoticesToStderr is the print loop's own test: the
// compiler's Notices are data (providercompiler.Result.Notices), and until
// this test existed, nothing exercised the loop in run() that turns them
// into stderr output -- a bug there (wrong writer, wrong field, a dropped
// loop) would have shipped invisibly. Bootstrap and policy are a minimal,
// self-contained pair (not the frozen dns-record testdata, which other
// tests here pin for unrelated reasons): one Computed-only string field
// whose bootstrap constraint carries a pattern and whose policy declares
// CustomType timetypes.GoDurationType -- exactly the shape that makes
// deriveConstraintValidators skip the derived pattern and record a notice.
func TestRunPrintsCompilerNoticesToStderr(t *testing.T) {
	bootstrapPath := filepath.Join(t.TempDir(), "duration.bootstrap.json")
	writeFile(t, bootstrapPath, `{
		"format_version": 1,
		"source": {
			"repository": "github.com/ubiquiti-community/go-unifi",
			"commit": "e255518385e0104eb838be56c2a491de158f3194",
			"specification_sha256": "3ddcc597a631259089c823553f3bf696725ad0bbf7d78d2f412b111e8e3427ad"
		},
		"resource": {
			"name": "unifi_duration_probe",
			"fields": [
				{
					"name": "idle_timeout",
					"type": "string",
					"constraint": {"pattern": "[0-9]{1,4}"}
				}
			]
		}
	}`)
	policyPath := filepath.Join(t.TempDir(), "duration.policy.json")
	writeFile(t, policyPath, `{
		"format_version": 1,
		"surface_kind": "managed_resource",
		"resource": "unifi_duration_probe",
		"source_specification_sha256": "3ddcc597a631259089c823553f3bf696725ad0bbf7d78d2f412b111e8e3427ad",
		"fields": [
			{
				"structural_name": "idle_timeout",
				"terraform_name": "idle_timeout",
				"disposition": "managed",
				"attribute": {
					"computed_optional_required": "computed",
					"description": "Idle timeout, as a Go duration string.",
					"custom_type": {
						"import": {"path": "github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"},
						"type": "timetypes.GoDurationType{}",
						"value_type": "timetypes.GoDuration"
					}
				}
			}
		]
	}`)

	var stderr bytes.Buffer
	exitCode := run([]string{
		"-bootstrap", bootstrapPath,
		"-policy", policyPath,
		"-artifact-prefix", "duration_probe",
		"-output-dir", t.TempDir(),
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	want := "skipped pattern derivation for unifi_duration_probe.idle_timeout: Go-duration custom type"
	if !strings.Contains(stderr.String(), want) {
		t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
}

// TestRunDerivesRequirednessThroughTheBehaviorFlag proves the -behavior
// plumbing end to end: the wrapper on disk reaches Compile and flips a
// measured wire to required in the written schema.
func TestRunDerivesRequirednessThroughTheBehaviorFlag(t *testing.T) {
	dir := t.TempDir()
	bootstrapPath := filepath.Join(dir, "bootstrap.json")
	policyPath := filepath.Join(dir, "policy.json")
	behaviorPath := filepath.Join(dir, "behavior.json")
	writeFile(t, bootstrapPath, `{
		"format_version": 1,
		"source": {"repository": "r", "commit": "c", "specification_sha256": "d"},
		"resource": {
			"name": "unifi_nat_probe",
			"struct": "Nat",
			"fields": [{"name": "protocol", "type": "string"}]
		}
	}`)
	writeFile(t, policyPath, `{
		"format_version": 1,
		"surface_kind": "managed_resource",
		"resource": "unifi_nat_probe",
		"source_specification_sha256": "d",
		"description": "",
		"fields": [
			{"structural_name": "protocol", "terraform_name": "protocol", "disposition": "managed",
			 "attribute": {"computed_optional_required": "optional"}}
		],
		"provider_owned": []
	}`)
	writeFile(t, behaviorPath, `{
		"format_version": 1,
		"source": {"repository": "r", "commit": "c", "specification_sha256": "d"},
		"behavior": {"writes": {"Nat": {"required_on_create": ["protocol"]}}}
	}`)
	outputDir := t.TempDir()
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-bootstrap", bootstrapPath,
		"-policy", policyPath,
		"-behavior", behaviorPath,
		"-artifact-prefix", "nat_probe",
		"-output-dir", outputDir,
		"-schema-dir", outputDir,
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	source, err := os.ReadFile(filepath.Join(outputDir, "resource_unifi_nat_probe", "unifi_nat_probe_resource_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`"protocol": schema\.StringAttribute\{\s+Required: +true,`).Match(source) {
		t.Fatalf("protocol is not required, derived from the artifact over the policy's optional:\n%s", source)
	}
}

// The one-writer rule reads the other surfaces' reports from the output
// directory, so the reader has to find every report there and nothing else.
func TestReadMappingReportsReadsEveryReportInTheOutputDirectory(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"network.mapping.json":      `{"resource":"unifi_network"}`,
		"network.impact.json":       `{}`,
		"setting_mdns.mapping.json": `{"resource":"unifi_setting"}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := readMappingReports(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{
		"network.mapping.json":      []byte(files["network.mapping.json"]),
		"setting_mdns.mapping.json": []byte(files["setting_mdns.mapping.json"]),
	}
	if !reflect.DeepEqual(reports, want) {
		t.Errorf("readMappingReports() = %q, want %q", reports, want)
	}

	// A first generation has no output directory yet.
	if reports, err := readMappingReports(filepath.Join(dir, "absent")); err != nil || len(reports) != 0 {
		t.Errorf("readMappingReports(absent) = %v, %v, want none", reports, err)
	}
}

// Surfaces read each other's mapping reports, so one batch run has to leave
// nothing for a second to change.
func TestRunCompilesAPolicyDirectoryIdempotently(t *testing.T) {
	dir := t.TempDir()
	for from, to := range map[string]string{
		"testdata/dns-record-v1.102.0.bootstrap.json": "bootstrap-dns-record.json",
		"testdata/dns-record-v1.102.0.policy.json":    "policy/dns_record.json",
	} {
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, to)), 0o750); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, to), string(data))
	}
	writeFile(t, filepath.Join(dir, "policy", "surface-blockers.json"), `{}`)
	args := []string{
		"-policy-dir", filepath.Join(dir, "policy"),
		"-bootstrap-prefix", filepath.Join(dir, "bootstrap-"),
		"-output-dir", filepath.Join(dir, "reports"),
		"-schema-dir", filepath.Join(dir, "schemas"),
	}
	outputs := []string{
		"reports/dns_record.mapping.json",
		"schemas/resource_dns_record/dns_record_resource_gen.go",
	}
	runs := make([]map[string][]byte, 2)
	for i := range runs {
		var stderr bytes.Buffer
		if exitCode := run(args, &stderr); exitCode != 0 {
			t.Fatalf("run %d exit code = %d, stderr = %s", i+1, exitCode, stderr.String())
		}
		runs[i] = map[string][]byte{}
		for _, name := range outputs {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			runs[i][name] = data
		}
	}
	if !reflect.DeepEqual(runs[0], runs[1]) {
		t.Fatal("a second run changed the output of the first")
	}
}
