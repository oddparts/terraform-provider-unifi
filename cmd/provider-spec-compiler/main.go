package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"oddparts.dev/terraform-provider-unifi/internal/cmdio"
	"oddparts.dev/terraform-provider-unifi/internal/providercompiler"
)

var artifactPrefixPattern = regexp.MustCompile(`^[a-z0-9_]+$`)

type generatedArtifact struct {
	name string
	data []byte
}

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("provider-spec-compiler", flag.ContinueOnError)
	flags.SetOutput(stderr)
	policyPath := flags.String("policy", "", "path to the provider policy")
	artifactPrefix := flags.String("artifact-prefix", "", "prefix for generated artifact names")
	policyDir := flags.String("policy-dir", "", "compile every surface policy in this directory, instead of one -policy")
	outputDir := flags.String("output-dir", "", "directory for generated compiler artifacts (optional with -policy-dir)")
	schemaDir := flags.String("schema-dir", "", "directory to write the Go schema packages under (optional)")
	surfaceFile := flags.String("surface-file", "", "with -policy-dir: file to write the surface package's table to (optional)")
	descriptorsDir := flags.String("descriptors", "", "with -policy-dir: directory for generated kit descriptors (optional)")
	// Off by default: a grouping is also how an ordinary nested attribute is
	// declared, on surfaces with no Composite section at all, and
	// <artifact-prefix>_<grouping>.mapping.json can then collide with an
	// unrelated surface's own <that-name>.mapping.json (e.g. unifi_client's
	// "qos_rate" grouping against the standalone unifi_client_qos_rate
	// resource). Only a policy whose groupings are themselves Composite
	// sections -- currently just setting.json -- passes this.
	emitGroupingMappings := flags.Bool("emit-grouping-mappings", false, "also write a mapping report per grouping, for a surface whose groupings are Composite sections")
	groupingMappingsFor := flags.String("grouping-mappings-for", "", "with -policy-dir: the artifact prefix that gets -emit-grouping-mappings")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "positional arguments are not supported")
		return 2
	}

	var surfaces []policySurface
	if *policyDir != "" {
		if (*outputDir == "" && *schemaDir == "" && *surfaceFile == "" && *descriptorsDir == "") || *policyPath != "" || *artifactPrefix != "" {
			fmt.Fprintln(stderr, "policy-dir needs at least one output flag, and takes no policy or artifact-prefix")
			return 2
		}
		var err error
		if surfaces, err = surfacesIn(*policyDir, *groupingMappingsFor); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		if *policyPath == "" || *artifactPrefix == "" || *outputDir == "" {
			fmt.Fprintln(stderr, "policy, artifact-prefix, and output-dir are required")
			return 2
		}
		if !artifactPrefixPattern.MatchString(*artifactPrefix) {
			fmt.Fprintln(stderr, "artifact-prefix must match [a-z0-9_]+")
			return 2
		}
		surfaces = []policySurface{{*artifactPrefix, *policyPath, *emitGroupingMappings}}
	}

	sdk, err := providercompiler.LoadSDK()
	if err != nil {
		fmt.Fprintf(stderr, "read go-unifi's facts: %v\n", err)
		return 1
	}

	reports := map[string][]byte{}
	if *outputDir != "" {
		// The other surfaces' committed reports say which attributes already
		// write a stored value; see providercompiler.CompileInput.MappingReports.
		if reports, err = readMappingReports(*outputDir); err != nil {
			fmt.Fprintf(stderr, "read mapping reports: %v\n", err)
			return 1
		}
	}

	// Surfaces read each other's reports, so recompile until none changes:
	// one run then leaves nothing for a second run to alter.
	var results []providercompiler.Result
	for pass := 1; ; pass++ {
		next := maps.Clone(reports)
		results = results[:0]
		for _, s := range surfaces {
			result, err := compile(s, sdk, next)
			if err != nil {
				fmt.Fprintf(stderr, "%s: %v\n", s.prefix, err)
				return 1
			}
			for _, artifact := range mappingArtifacts(s, result) {
				next[artifact.name] = artifact.data
			}
			results = append(results, result)
		}
		if maps.EqualFunc(next, reports, bytes.Equal) {
			break
		}
		if pass == 4 {
			fmt.Fprintln(stderr, "mapping reports did not settle: two surfaces keep changing each other")
			return 1
		}
		reports = next
	}

	if *surfaceFile != "" {
		var resources []providercompiler.SurfaceResource
		for _, result := range results {
			resources = append(resources, result.Surface...)
		}
		source, err := providercompiler.EmitSurface(resources)
		if err != nil {
			fmt.Fprintf(stderr, "emit surface: %v\n", err)
			return 1
		}
		if err := cmdio.WriteAtomic(*surfaceFile, source, cmdio.NoParentDir(), cmdio.Mode(0o644)); err != nil {
			fmt.Fprintf(stderr, "write %s: %v\n", *surfaceFile, err)
			return 1
		}
	}

	for i, s := range surfaces {
		result := results[i]
		// Notices are not errors -- the compile already succeeded -- but they
		// are worth a human seeing, so every plain go generate run (and its CI
		// log) carries them without anyone having to know to grep the
		// compiler's source for the fallback that produced them.
		for _, notice := range result.Notices {
			fmt.Fprintln(stderr, notice)
		}
		if *outputDir != "" {
			if err := os.MkdirAll(*outputDir, 0o750); err != nil {
				fmt.Fprintf(stderr, "create output directory: %v\n", err)
				return 1
			}
			for _, artifact := range mappingArtifacts(s, result) {
				if err := cmdio.WriteAtomic(filepath.Join(*outputDir, artifact.name), artifact.data, cmdio.NoParentDir(), cmdio.Mode(0o644)); err != nil {
					fmt.Fprintf(stderr, "write %s: %v\n", artifact.name, err)
					return 1
				}
			}
		}
		if *schemaDir != "" && len(result.Schema) > 0 {
			path := filepath.Join(*schemaDir, result.SchemaPackage, result.SchemaFile)
			if err := cmdio.WriteAtomic(path, result.Schema, cmdio.Mode(0o644)); err != nil {
				fmt.Fprintf(stderr, "write %s: %v\n", path, err)
				return 1
			}
		}
	}
	if *descriptorsDir != "" {
		if err := emitDescriptors(context.Background(), *descriptorsDir, reports); err != nil {
			fmt.Fprintf(stderr, "emit descriptors: %v\n", err)
			return 1
		}
	}
	return 0
}

type policySurface struct {
	prefix, policyPath string
	groupingMappings   bool
}

// surfacesIn lists the surface policies in dir, in name order.
func surfacesIn(dir, groupingMappingsFor string) ([]policySurface, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var surfaces []policySurface
	for _, path := range paths {
		name := filepath.Base(path)
		// The ledger that lives beside the policies.
		if name == "resource-decisions.json" {
			continue
		}
		prefix := strings.TrimSuffix(name, ".json")
		surfaces = append(surfaces, policySurface{
			prefix:           prefix,
			policyPath:       path,
			groupingMappings: prefix == groupingMappingsFor,
		})
	}
	if len(surfaces) == 0 {
		return nil, fmt.Errorf("no surface policy in %s", dir)
	}
	return surfaces, nil
}

// compile compiles one surface.
func compile(s policySurface, sdk *providercompiler.SDK, reports map[string][]byte) (providercompiler.Result, error) {
	policy, err := os.ReadFile(s.policyPath)
	if err != nil {
		return providercompiler.Result{}, fmt.Errorf("read policy: %w", err)
	}
	result, err := providercompiler.Compile(providercompiler.CompileInput{Policy: policy, SDK: sdk, MappingReports: reports})
	if err != nil {
		return providercompiler.Result{}, fmt.Errorf("compile: %w", err)
	}
	return result, nil
}

// mappingArtifacts lists the mapping reports a surface commits.
func mappingArtifacts(s policySurface, result providercompiler.Result) []generatedArtifact {
	var artifacts []generatedArtifact
	// A list resource's report is empty by design; see providercompiler.Compile.
	if len(result.MappingReport) > 0 {
		artifacts = append(artifacts, generatedArtifact{s.prefix + ".mapping.json", result.MappingReport})
	}
	if s.groupingMappings {
		// Sorted, not map order, so every run writes the same artifact list.
		for _, name := range cmdio.SortedKeys(result.GroupingMappingReports) {
			artifacts = append(artifacts, generatedArtifact{
				name: s.prefix + "_" + name + ".mapping.json",
				data: result.GroupingMappingReports[name],
			})
		}
	}
	return artifacts
}

// readMappingReports reads every mapping report already in dir, keyed by file
// name. A directory that does not exist yet holds none.
func readMappingReports(dir string) (map[string][]byte, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.mapping.json"))
	if err != nil {
		return nil, err
	}
	reports := make(map[string][]byte, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path) // #nosec G304 -- path is a glob match under the -output-dir build-time flag
		if err != nil {
			return nil, err
		}
		reports[filepath.Base(path)] = data
	}
	return reports, nil
}
