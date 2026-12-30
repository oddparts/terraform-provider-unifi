package livetest

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A new controller release needs the SDK, and the acceptance lanes look for
// these versions, so a version bump on its own must not be proposed.
func TestRenovateOnlyRefreshesControllerDigests(t *testing.T) {
	content, err := os.ReadFile("../../renovate.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Rules []struct {
			Packages []string `json:"matchPackageNames"`
			Current  string   `json:"matchCurrentValue"`
			Types    []string `json:"matchUpdateTypes"`
			Enabled  *bool    `json:"enabled"`
		} `json:"packageRules"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	images := []string{DefaultUOSConsoleImage, UOSMigratedImage, UOSMigratedZBFImage, DefaultUOSUpgradeImage}
	for _, image := range controllerImages {
		images = append(images, image)
	}
	for _, image := range images {
		tagged, _, _ := strings.Cut(image, "@")
		name, tag, _ := strings.Cut(tagged, ":")
		held := false
		for _, rule := range config.Rules {
			if rule.Enabled == nil || *rule.Enabled || !slices.Contains(rule.Packages, name) {
				continue
			}
			held = held || regexp.MustCompile(strings.Trim(rule.Current, "/")).MatchString(tag) &&
				slices.Contains(rule.Types, "minor") && slices.Contains(rule.Types, "patch")
		}
		if !held {
			t.Errorf("Renovate would propose a new version of %s", tagged)
		}
	}
}
