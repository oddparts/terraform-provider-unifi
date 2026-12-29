// Command validate-examples validates every directory under examples/ against
// the provider built from this tree.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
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

	var failures []error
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
		return fmt.Errorf("%d problems in %d example directories:\n%w", len(failures), validated, errors.Join(failures...))
	}
	log.Printf("%d example directories are valid", validated)
	return nil
}
