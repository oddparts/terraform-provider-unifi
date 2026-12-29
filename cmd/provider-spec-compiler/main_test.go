package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// policyFile is a committed policy.
func policyFile(prefix string) string {
	return filepath.Join("..", "..", "provider-codegen", "policy", prefix+".json")
}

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
			"-policy", policyFile("dns_record"),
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
	if len(mapping.Fields) == 0 || len(mapping.ProviderOwned) != 3 {
		t.Fatalf("mapping counts = %d structural, %d provider-owned; want some and 3", len(mapping.Fields), len(mapping.ProviderOwned))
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
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	writeFile(t, policyPath, `{
		"format_version": 1,
		"surface_kind": "list_resource",
		"resource": "unifi_site",
		"sdk_structs": ["Site"],
		"description": "",
		"fields": [],
		"omitted": ["_id", "desc", "name"],
		"provider_owned": []
	}`)
	outputDir := t.TempDir()
	var stderr bytes.Buffer
	exitCode := run([]string{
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
	requested := t.TempDir()
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-policy", policyFile("setting"),
		"-artifact-prefix", "setting",
		"-output-dir", requested,
		"-emit-grouping-mappings",
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	for _, name := range []string{
		"setting.mapping.json",
		"setting_mgmt.mapping.json",
		"setting_usg.mapping.json",
	} {
		if _, err := os.Stat(filepath.Join(requested, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	notRequested := t.TempDir()
	exitCode = run([]string{
		"-policy", policyFile("setting"),
		"-artifact-prefix", "setting",
		"-output-dir", notRequested,
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() without -emit-grouping-mappings exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	for _, name := range []string{"setting_mgmt.mapping.json", "setting_usg.mapping.json"} {
		if _, err := os.Stat(filepath.Join(notRequested, name)); !os.IsNotExist(err) {
			t.Errorf("%s stat = %v, want it not to exist without -emit-grouping-mappings", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(notRequested, "setting.mapping.json")); err != nil {
		t.Errorf("setting.mapping.json: %v", err)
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
		"-policy", policyFile("dns_record"),
		"-artifact-prefix", "../dns-record",
		"-output-dir", t.TempDir(),
	}, &stderr)
	if exitCode == 0 || !bytes.Contains(stderr.Bytes(), []byte("artifact-prefix")) {
		t.Fatalf("run() exit code = %d, stderr = %q", exitCode, stderr.String())
	}
}

// The compiler's notices are data; run is what prints them.
func TestRunPrintsCompilerNoticesToStderr(t *testing.T) {
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-policy", policyFile("port_profile"),
		"-artifact-prefix", "port_profile",
		"-output-dir", t.TempDir(),
	}, &stderr)
	if exitCode != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", exitCode, stderr.String())
	}
	want := "skipped pattern derivation for unifi_port_profile.dot1x_idle_timeout: Go-duration custom type"
	if !strings.Contains(stderr.String(), want) {
		t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), want)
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
	policy, err := os.ReadFile(policyFile("dns_record"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "policy"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "policy", "dns_record.json"), string(policy))
	writeFile(t, filepath.Join(dir, "policy", "resource-decisions.json"), `{}`)
	args := []string{
		"-policy-dir", filepath.Join(dir, "policy"),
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
