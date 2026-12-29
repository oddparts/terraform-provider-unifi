// Command validate-examples validates examples/ against the provider built from
// this tree, requires an example and import command per importable resource, and
// keeps wording about how the provider is developed out of the user docs.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi"
)

const (
	source = "registry.terraform.io/oddparts/unifi"
	// The harness supplies what every example leaves to the reader.
	requirements = `terraform {
  required_providers {
    unifi = { source = "` + source + `" }
  }
}
`
)

func main() {
	tofu := flag.String("tofu", "tofu", "OpenTofu binary")
	terraform := flag.String("terraform", "terraform",
		"Terraform binary, for list resources and actions, which OpenTofu does not have")
	flag.Parse()
	if err := run(context.Background(), *tofu, *terraform); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, tofu, terraform string) error {
	work, err := os.MkdirTemp("", "validate-examples-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	build := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(work, "terraform-provider-unifi"), ".")
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build provider: %w\n%s", err, out)
	}
	cliConfig := filepath.Join(work, "cli.tfrc")
	overrides := fmt.Sprintf("provider_installation {\n  dev_overrides {\n    %q = %q\n  }\n  direct {}\n}\n", source, work)
	if err := os.WriteFile(cliConfig, []byte(overrides), 0o600); err != nil {
		return err
	}

	dirs, err := filepath.Glob("examples/*/*")
	if err != nil {
		return err
	}
	dirs = append(dirs, "examples/provider")

	failures := missing(ctx)
	wording, err := internalWording("docs")
	if err != nil {
		return err
	}
	failures = append(failures, wording...)
	validated := 0
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err != nil {
			return err
		} else if !info.IsDir() || dir == "examples/provider/provider" {
			continue
		}
		scratch := filepath.Join(work, "config", dir)
		if err := os.CopyFS(scratch, os.DirFS(dir)); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(scratch, "harness_requirements.tf"), []byte(requirements), 0o600); err != nil {
			return err
		}

		bin, args := tofu, []string{"validate", "-no-color"}
		switch filepath.Base(filepath.Dir(dir)) {
		case "actions":
			bin = terraform
		case "list-resources":
			bin, args = terraform, append(args, "-query")
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = scratch
		cmd.Env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+cliConfig)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			failures = append(failures, fmt.Errorf("%s:\n%s", dir, out))
		} else if err != nil {
			return err
		}
		validated++
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d problems in the docs and %d example directories:\n%w", len(failures), validated, errors.Join(failures...))
	}
	log.Printf("%d example directories are valid", validated)
	return nil
}

// missing reports importable resources without an example or an import command.
func missing(ctx context.Context) []error {
	var problems []error
	for _, newResource := range unifi.New().Resources(ctx) {
		r := newResource()
		if _, ok := r.(resource.ResourceWithImportState); !ok {
			continue
		}
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "unifi"}, &meta)
		dir := filepath.Join("examples/resources", meta.TypeName)

		if _, err := os.Stat(filepath.Join(dir, "resource.tf")); errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, fmt.Errorf("%s: no resource.tf", dir))
		}
		config, _ := os.ReadFile(filepath.Join(dir, "resource.tf"))
		script, _ := os.ReadFile(filepath.Join(dir, "import.sh"))
		command := regexp.MustCompile(`(?m)^terraform import ` + meta.TypeName + `\.(\w+) \S`)
		commands := command.FindAllSubmatch(script, -1)
		if len(commands) == 0 {
			problems = append(problems, fmt.Errorf("%s: no import.sh with a terraform import %s command", dir, meta.TypeName))
		}
		for _, match := range commands {
			declaration := fmt.Sprintf("resource %q %q", meta.TypeName, match[1])
			if !bytes.Contains(config, []byte(declaration)) {
				problems = append(problems, fmt.Errorf("%s: import.sh imports %s, which resource.tf does not declare", dir, match[1]))
			}
		}
	}
	return problems
}

var internalWords = regexp.MustCompile(
	`(?i)go-unifi|\bSDK\b|measured (?:on|against|by)|not (?:been )?measured|pinned controller|` +
		`confirmed live|releases? tested|\(observed|as observed|\buntested\b`)

// internalWording reports lines of the user docs under dir that speak of the
// provider's internals. docs/development is for contributors.
func internalWording(dir string) ([]error, error) {
	var problems []error
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case path == filepath.Join(dir, "development"):
			return fs.SkipDir
		case entry.IsDir() || filepath.Ext(path) != ".md":
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range bytes.Split(text, []byte("\n")) {
			if found := internalWords.Find(line); found != nil {
				problems = append(problems, fmt.Errorf("%s:%d: %q does not belong in the user docs", path, i+1, found))
			}
		}
		return nil
	})
	return problems, err
}
