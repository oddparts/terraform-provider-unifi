package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The gate trusts a green acceptance run, so this runs the step that decides
// whether a lane was green on reports it must refuse or accept.
func TestLaneCheck(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/" + liveWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	_, step, found := strings.Cut(string(workflow), "- name: Fail a lane that tested nothing\n")
	_, script, hasRun := strings.Cut(step, "        run: |\n")
	script, _, ends := strings.Cut(script, "\n\n")
	if !found || !hasRun || !ends {
		t.Fatal("the lane check step is not where this test looks")
	}
	mandatory := regexp.MustCompile(`(?m)^ {14}(TestAcc\S+?)(?: \\)?$`).FindAllStringSubmatch(script, -1)
	var all []string
	for _, m := range mandatory {
		all = append(all, m[1])
	}
	radio := "TestAccDeviceFramework_radioTableImport"
	var withoutRadio []string
	for _, name := range all {
		if name != radio {
			withoutRadio = append(withoutRadio, name)
		}
	}

	for _, c := range []struct {
		name          string
		run, emulated string
		passed        []string
		skipped       string
		wantFailure   bool
	}{
		{name: "full run", emulated: "1", passed: all},
		{name: "unit test only", run: "^TestNew$", emulated: "1", passed: []string{"TestNew"}, wantFailure: true},
		{name: "radio skipped", emulated: "1", passed: withoutRadio, skipped: radio, wantFailure: true},
		{name: "narrowed to one test", run: "TestAccSite", emulated: "1", passed: []string{"TestAccSite_basic"}},
		{name: "lane without emulators", passed: []string{"TestAccSite_basic"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			report := ""
			for _, name := range c.passed {
				report += `{"Action":"pass","Package":"p","Test":"` + name + `","Elapsed":1}` + "\n"
			}
			skipped := ""
			if c.skipped != "" {
				report += `{"Action":"skip","Package":"p","Test":"` + c.skipped + `","Elapsed":1}` + "\n"
				skipped = "<skipped/>\n"
			}
			junit := `<testsuites tests="99" failures="0" errors="0">` + "\n" + skipped
			for name, content := range map[string]string{"acctest.json": report, "junit.xml": junit} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// The shell the runner uses for a run step.
			command := exec.Command("bash", "-e", "-o", "pipefail", "-c", script)
			command.Dir = dir
			command.Env = append(os.Environ(), `MARKER="Package"`, "EMULATED="+c.emulated, "RUN="+c.run)
			out, err := command.CombinedOutput()
			if (err != nil) != c.wantFailure {
				t.Errorf("failed: %v, want failure: %t\n%s", err, c.wantFailure, out)
			}
		})
	}
}
