package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

// The fixtures are the forge's own answers for one commit, cut down to the
// fields the gate reads: its live runs passed, its Build failed on main.
const recorded = "d2bf70cf45fb25bc132b9a8b005d208e9963432b"

func fixtures(t *testing.T) ([]status, []actionRun) {
	t.Helper()
	var statuses []status
	var runs struct {
		Runs []actionRun `json:"workflow_runs"`
	}
	for file, into := range map[string]any{"testdata/statuses.json": &statuses, "testdata/runs.json": &runs} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	return statuses, runs.Runs
}

// forge serves one page of each, then empty pages.
func forge(t *testing.T, statuses []status, runs []actionRun) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, a := statuses, runs
		if r.URL.Query().Get("page") != "1" {
			s, a = []status{}, nil
		}
		var body any = s
		if strings.HasSuffix(r.URL.Path, "/actions/runs") {
			body = map[string]any{"workflow_runs": a}
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(server.Close)
	t.Setenv("GITHUB_API_URL", server.URL)
	t.Setenv("GITHUB_REPOSITORY", "owner/repo")
}

func liveRun(id int64, state, sha, payload string) actionRun {
	return actionRun{ID: id, TriggerEvent: "workflow_dispatch", Status: state, CommitSHA: sha, EventPayload: payload}
}

func TestMissingChecks(t *testing.T) {
	statuses, runs := fixtures(t)
	// Newer than the recording.
	statuses = append(statuses, status{ID: 1, Context: "CI/CD / Validate examples (push)", Status: "success"})
	red := "CI/CD / Build: failure"
	failed := []string{red}
	later := func(context, state string) []status {
		return append(slices.Clone(statuses), status{ID: 1 << 40, Context: context, Status: state})
	}
	rebuilt := later("CI/CD / Build (push)", "success")
	other := strings.Repeat("0", 40)

	for _, tc := range []struct {
		name     string
		statuses []status
		runs     []actionRun
		want     []string
	}{
		{"failed build", statuses, runs, failed},
		{"newest status wins", rebuilt, runs, nil},
		{"dispatch of the commit", rebuilt, []actionRun{
			liveRun(1, "success", recorded, `{"inputs":{"ref":"`+recorded+`"}}`),
		}, nil},
		{"dispatch of another ref is no evidence", rebuilt, []actionRun{
			liveRun(1, "success", recorded, `{"inputs":{"ref":"`+other+`"}}`),
		}, []string{"full run of " + liveWorkflow + ": none"}},
		{"dispatch with every test selected", rebuilt, []actionRun{
			liveRun(1, "success", recorded, `{"inputs":{"ref":"","run":"","controller":"all"}}`),
		}, nil},
		{"dispatch narrowed by test pattern is no evidence", rebuilt, []actionRun{
			liveRun(1, "success", recorded, `{"inputs":{"run":"TestAccSite","controller":"all"}}`),
		}, []string{"full run of " + liveWorkflow + ": none"}},
		{"dispatch narrowed by controller is no evidence", rebuilt, []actionRun{
			liveRun(1, "success", recorded, `{"inputs":{"run":"","controller":"10.6.109"}}`),
		}, []string{"full run of " + liveWorkflow + ": none"}},
		{"another commit's run", rebuilt, []actionRun{
			liveRun(1, "success", other, `{}`),
		}, []string{"full run of " + liveWorkflow + ": none"}},
		{"newer run still going", rebuilt, []actionRun{
			liveRun(1, "success", recorded, `{}`), liveRun(2, "running", recorded, `{}`),
		}, []string{"full run of " + liveWorkflow + ": running"}},
		{"nothing at all", []status{}, nil, append(suffixed(requiredChecks, ": none"), "full run of "+liveWorkflow+": none")},
		{"skipped is not success", later("CI/CD / forge-test (push)", "skipped"), runs, []string{red, "CI/CD / forge-test: skipped"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forge(t, tc.statuses, tc.runs)
			got, err := missingChecks(recorded)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("missing %q, want %q", got, tc.want)
			}
		})
	}
}

func suffixed(names []string, suffix string) (out []string) {
	for _, n := range names {
		out = append(out, n+suffix)
	}
	return out
}

func mustGit(t *testing.T, args ...string) string {
	t.Helper()
	out, err := git(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// repository leaves the test in a clone whose main has one pushed commit.
func repository(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.invalid")
	}
	origin, clone := t.TempDir(), t.TempDir()
	mustGit(t, "init", "-q", "--bare", "-b", "main", origin)
	mustGit(t, "clone", "-q", origin, clone)
	t.Chdir(clone)
	mustGit(t, "commit", "-q", "--allow-empty", "-m", "one")
	mustGit(t, "push", "-q", "origin", "HEAD:main")
	return mustGit(t, "rev-parse", "HEAD")
}

func TestCut(t *testing.T) {
	sha := repository(t)
	var statuses []status
	for i, check := range requiredChecks {
		statuses = append(statuses, status{ID: int64(i + 1), Context: check + " (pull_request)", Status: "success"})
	}

	forge(t, statuses, nil)
	if err := cut("v1.2.3", sha); err == nil || !strings.Contains(err.Error(), liveWorkflow) {
		t.Fatalf("cut without a live run: %v", err)
	}
	if err := run([]string{"check", sha}); err == nil || !strings.Contains(err.Error(), liveWorkflow) {
		t.Fatalf("check without a live run: %v", err)
	}
	if tags := mustGit(t, "ls-remote", "--tags", "origin"); tags != "" {
		t.Fatalf("a refused cut pushed %s", tags)
	}

	forge(t, statuses, []actionRun{liveRun(1, "success", sha, `{}`)})
	if err := run([]string{"check", sha}); err != nil {
		t.Fatal(err)
	}
	if tags := mustGit(t, "ls-remote", "--tags", "origin"); tags != "" {
		t.Fatalf("check pushed %s", tags)
	}
	for _, bad := range [][2]string{{"1.2.3", sha}, {"v1.2.3", sha[:12]}} {
		if err := cut(bad[0], bad[1]); err == nil {
			t.Errorf("cut %v passed", bad)
		}
	}
	if err := cut("v1.2.3", sha); err != nil {
		t.Fatal(err)
	}
	if tags := mustGit(t, "ls-remote", "--tags", "origin"); !strings.Contains(tags, "refs/tags/v1.2.3") {
		t.Fatalf("tag not pushed: %q", tags)
	}
	if err := verify("v1.2.3"); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRefuses(t *testing.T) {
	sha := repository(t)
	checked := "Checked-commit: " + sha
	mustGit(t, "tag", "v1.0.0")
	mustGit(t, "tag", "-a", "v1.0.1", "-m", "by hand")
	mustGit(t, "tag", "-a", "v1.0.2", "-m", "Checked-commit: "+strings.Repeat("0", 40))
	mustGit(t, "tag", "-a", "v1.0.3", "-m", checked)
	mustGit(t, "update-ref", "refs/tags/v2.0.0", "refs/tags/v1.0.3")
	mustGit(t, "checkout", "-q", "-b", "side")
	mustGit(t, "commit", "-q", "--allow-empty", "-m", "off main")
	mustGit(t, "tag", "-a", "v1.0.4", "-m", "Checked-commit: "+mustGit(t, "rev-parse", "HEAD"))
	mustGit(t, "push", "-q", "origin", "--tags")

	for tag, want := range map[string]string{
		"v1.0.0": "not an annotated tag",
		"v1.0.1": "no Checked-commit line",
		"v1.0.2": "but says Checked-commit",
		"v2.0.0": "made for another name",
		"v1.0.3": "checked out",
		"v1.0.4": "not on main",
	} {
		if err := verify(tag); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("verify %s: %v, want %q", tag, err, want)
		}
	}
}
