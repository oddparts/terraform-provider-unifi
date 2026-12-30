package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The import guide removes resources from state. It must pick them by
// provider, as an address may say "unifi" about anything.
func TestGuideRemovesOnlyUnifiResources(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("the guide's commands need jq")
	}
	guide, err := os.ReadFile("../../templates/guides/moving-from-another-provider.md.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(guide), "## Importing instead")
	section, _, _ = strings.Cut(section, "### 3. Change the provider")
	var script strings.Builder
	for _, block := range regexp.MustCompile("(?s)```shell\n(.*?)```").FindAllStringSubmatch(section, -1) {
		script.WriteString(block[1])
	}

	const (
		community = "registry.terraform.io/ubiquiti-community/unifi"
		paultyng  = "registry.opentofu.org/paultyng/unifi"
		aws       = "registry.terraform.io/hashicorp/aws"
	)
	resource := func(module, mode, kind, name, provider, instance string) string {
		at := ""
		if module != "" {
			at = `"module":"` + strings.ReplaceAll(module, `"`, `\"`) + `",`
		}
		return `{` + at + `"mode":"` + mode + `","type":"` + kind + `","name":"` + name + `",` +
			`"provider":"provider[\"` + provider + `\"]","instances":[` + instance + `]}`
	}
	state := `{"version":4,"resources":[` + strings.Join([]string{
		resource("", "managed", "unifi_network", "lan", community, `{}`),
		resource("", "data", "unifi_network", "wan", community, `{}`),
		resource("", "managed", "aws_instance", "unifi_host", aws, `{}`),
		resource("module.unifi_lab", "managed", "aws_route53_record", "gateway", aws, `{}`),
		resource(`module.unifi_lab["a"]`, "managed", "unifi_user", "all", paultyng,
			`{"index_key":"a b"},{"index_key":1}`),
	}, ",") + `]}`
	want := []string{
		"unifi_network.lan", "data.unifi_network.wan",
		`module.unifi_lab["a"].unifi_user.all["a b"]`, `module.unifi_lab["a"].unifi_user.all[1]`,
	}
	every := append([]string{"aws_instance.unifi_host", "module.unifi_lab.aws_route53_record.gateway"}, want...)

	// A tofu that serves this state and records what it is told to remove.
	dir := t.TempDir()
	stub := `#!/bin/sh
case "$1 $2" in
"state pull") cat state.json ;;
"state list") cat addresses ;;
"state rm") printf '%s\n' "$3" >> removed ;;
esac
`
	files := map[string]string{"tofu": stub, "state.json": state, "addresses": strings.Join(every, "\n") + "\n"}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("sh", "-e", "-c", script.String())
	command.Dir = dir
	command.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("the guide's commands: %v\n%s", err, out)
	}
	removed, err := os.ReadFile(filepath.Join(dir, "removed"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(removed)), "\n")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("removed %q, want %q", got, want)
	}
}
