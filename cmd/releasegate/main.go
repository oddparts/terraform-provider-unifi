// Command releasegate keeps a release on a commit whose checks passed.
//
//	releasegate cut <version> <commit>   on the forge: check, tag and push
//	releasegate check <commit>           say what a commit still needs
//	releasegate verify <tag>             before publishing: refuse any other tag
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// requiredChecks are status contexts without their "(push)" or "(pull_request)"
// suffix.
var requiredChecks = []string{
	"CI/CD / Build",
	"CI/CD / GolangCI Lint",
	"CI/CD / forge-test",
	"CI/CD / Validate examples",
}

// liveWorkflow boots real controllers. Its scheduled and dispatched runs post
// no commit status, so the gate reads the runs themselves.
const liveWorkflow = "acctest.yaml"

// fullRun rejects a dispatch that tested another ref than the commit it ran on,
// or only some of the tests or controllers.
func fullRun(inputs map[string]string, sha string) bool {
	return (inputs["ref"] == "" || inputs["ref"] == sha) && inputs["run"] == "" &&
		(inputs["controller"] == "" || inputs["controller"] == "all")
}

var (
	versionRE = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	shaRE     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	checkedRE = regexp.MustCompile(`(?m)^Checked-commit: (.*)$`)
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "releasegate:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 3 && args[0] == "cut":
		return cut(args[1], args[2])
	case len(args) == 2 && args[0] == "check":
		return check(args[1])
	case len(args) == 2 && args[0] == "verify":
		return verify(args[1])
	}
	return errors.New("usage: releasegate cut <version> <commit> | check <commit> | verify <tag>")
}

func cut(version, sha string) error {
	if !versionRE.MatchString(version) {
		return fmt.Errorf("%q is not a vX.Y.Z version", version)
	}
	if err := check(sha); err != nil {
		return fmt.Errorf("not tagging %s: %w", version, err)
	}
	if _, err := git("tag", "-a", version, "-m", version, "-m", "Checked-commit: "+sha, sha); err != nil {
		return err
	}
	_, err := git("push", "origin", "refs/tags/"+version)
	return err
}

// check fails unless sha is on main and passed everything a release needs.
func check(sha string) error {
	if !shaRE.MatchString(sha) {
		return fmt.Errorf("%q is not a full commit sha", sha)
	}
	if err := onMain(sha); err != nil {
		return err
	}
	missing, err := missingChecks(sha)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s lacks:\n  %s", sha, strings.Join(missing, "\n  "))
	}
	return nil
}

func verify(tag string) error {
	ref := "refs/tags/" + tag
	// actions/checkout can leave the tag it was triggered by lightweight.
	if _, err := git("fetch", "--force", "origin", ref+":"+ref); err != nil {
		return err
	}
	if kind, err := git("cat-file", "-t", ref); err != nil || kind != "tag" {
		return fmt.Errorf("%s is not an annotated tag (%s): cut releases with the cut release workflow", tag, kind)
	}
	object, err := git("cat-file", "tag", ref)
	if err != nil {
		return err
	}
	if !strings.Contains(object, "\ntag "+tag+"\n") {
		return fmt.Errorf("the tag object behind %s was made for another name", tag)
	}
	commit, err := git("rev-parse", ref+"^{commit}")
	if err != nil {
		return err
	}
	checked := checkedRE.FindAllStringSubmatch(object, -1)
	if len(checked) == 0 {
		return fmt.Errorf("%s has no Checked-commit line: cut releases with the cut release workflow", tag)
	}
	for _, line := range checked {
		if line[1] != commit {
			return fmt.Errorf("%s points at %s but says Checked-commit: %s", tag, commit, line[1])
		}
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if head != commit {
		return fmt.Errorf("checked out %s, but %s is %s", head, tag, commit)
	}
	return onMain(commit)
}

func onMain(sha string) error {
	if _, err := git("merge-base", "--is-ancestor", sha, "origin/main"); err != nil {
		return fmt.Errorf("%s is not on main: %w", sha, err)
	}
	return nil
}

func git(args ...string) (string, error) {
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

type status struct {
	ID      int64  `json:"id"`
	Status  string `json:"status"`
	Context string `json:"context"`
}

type actionRun struct {
	ID           int64  `json:"id"`
	TriggerEvent string `json:"trigger_event"`
	Status       string `json:"status"`
	CommitSHA    string `json:"commit_sha"`
	EventPayload string `json:"event_payload"`
}

// missingChecks lists what sha still needs. The newest result of each check
// wins, and only success counts.
func missingChecks(sha string) ([]string, error) {
	var statuses []status
	for page := 1; ; page++ {
		var batch []status
		if err := get(fmt.Sprintf("statuses/%s?limit=50&page=%d", sha, page), &batch); err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		statuses = append(statuses, batch...)
	}
	var missing []string
	for _, check := range requiredChecks {
		var newest status
		for _, s := range statuses {
			if (s.Context == check+" (push)" || s.Context == check+" (pull_request)") && s.ID > newest.ID {
				newest = s
			}
		}
		if newest.Status != "success" {
			missing = append(missing, check+": "+orNone(newest.Status))
		}
	}

	var newest actionRun
	for page := 1; ; page++ {
		var batch struct {
			Runs []actionRun `json:"workflow_runs"`
		}
		query := url.Values{"head_sha": {sha}, "workflow_id": {liveWorkflow}, "limit": {"50"}, "page": {fmt.Sprint(page)}}
		if err := get("actions/runs?"+query.Encode(), &batch); err != nil {
			return nil, err
		}
		if len(batch.Runs) == 0 {
			break
		}
		for _, r := range batch.Runs {
			if !slices.Contains([]string{"schedule", "workflow_dispatch"}, r.TriggerEvent) ||
				r.CommitSHA != sha || r.ID < newest.ID {
				continue
			}
			var payload struct {
				Inputs map[string]string `json:"inputs"`
			}
			if err := json.Unmarshal([]byte(r.EventPayload), &payload); err != nil {
				return nil, fmt.Errorf("run %d: event payload: %w", r.ID, err)
			}
			if fullRun(payload.Inputs, sha) {
				newest = r
			}
		}
	}
	if newest.Status != "success" {
		missing = append(missing, "full run of "+liveWorkflow+": "+orNone(newest.Status))
	}
	return missing, nil
}

func orNone(status string) string {
	if status == "" {
		return "none"
	}
	return status
}

// get reads from this repository's API, as the runner describes it.
func get(path string, into any) error {
	address := os.Getenv("GITHUB_API_URL") + "/repos/" + os.Getenv("GITHUB_REPOSITORY") + "/" + path
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+os.Getenv("GITHUB_TOKEN"))
	client := &http.Client{Timeout: time.Minute}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(into)
}
