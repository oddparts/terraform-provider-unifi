// Command sdk-bootstrap derives a structural bootstrap from an SDK struct.
//
// Checkable only because `go generate` runs this and CI requires a clean tree
// afterwards: a hand-edited field or digest is overwritten and shows up as a diff.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"

	"oddparts.dev/go-unifi/unifi"
)

// A struct, not a map, so field order in the output stays deterministic.
type bootstrapDocument struct {
	FormatVersion int               `json:"format_version"`
	Source        bootstrapSource   `json:"source"`
	Resource      bootstrapResource `json:"resource"`
	// Companions are further SDK structs a surface projects, in the order named;
	// the lead stays in Resource, not companions[0], since identity follows it alone.
	Companions []bootstrapCompanion `json:"companions,omitempty"`
}

// bootstrapCompanion is one further struct, named by its Go type rather than a
// resource name -- the policy qualifies a field by this name.
type bootstrapCompanion struct {
	Struct string `json:"struct"`
	// Collection is the companion's own controller collection, which need not
	// be the lead's: unifi_client projects Client (user) and ClientGroup
	// (usergroup) together. See bootstrapResource.Collection.
	Collection string `json:"collection,omitempty"`
	// SchemaResource and Lifecycle: see bootstrapResource.
	SchemaResource string     `json:"schema_resource,omitempty"`
	Lifecycle      *lifecycle `json:"lifecycle,omitempty"`
	Fields         []field    `json:"fields"`
}

type bootstrapSource struct {
	Repository          string `json:"repository"`
	Version             string `json:"version,omitempty"`
	Commit              string `json:"commit,omitempty"`
	SpecificationSHA256 string `json:"specification_sha256"`
}

type bootstrapResource struct {
	Name string `json:"name"`
	// Struct is the lead SDK struct's Go type name. The SDK's behaviour
	// artifact keys write behaviour by this name, so the compiler needs it
	// recorded rather than re-derived from a resource name it cannot map back.
	Struct string `json:"struct"`
	// Collection is the controller collection the struct's records live in,
	// from the wire contract or else the client's rest path (see
	// resolveCollection) -- the key unifi.SensitiveFieldsByCollection uses.
	// Empty for a type neither names.
	Collection string `json:"collection,omitempty"`
	// SchemaResource is the SDK's own name for the type, from its published
	// wire contract: the key unifi.FieldLifecycle and the behaviour artifact
	// use, which for a settings section is not the Go type name
	// (settings.Usg is SettingUsg). Empty for a type the contract does not
	// describe.
	SchemaResource string `json:"schema_resource,omitempty"`
	// Lifecycle is unifi.FieldLifecycle's entry for the type itself, when
	// some release the SDK serves lacks it entirely.
	Lifecycle *lifecycle `json:"lifecycle,omitempty"`
	Fields    []field    `json:"fields"`
}

type field struct {
	Name   string  `json:"name"`
	Type   string  `json:"type"`
	Fields []field `json:"fields,omitempty"`
	// SecretCandidate flags a field named with UniFi's x_ wire prefix; it's a
	// candidate, not a verdict -- the policy decides omit/mask, and the compiler
	// refuses anything that does neither.
	SecretCandidate bool `json:"secret_candidate,omitempty"`
	// Sensitive is the controller's own verdict, copied from
	// unifi.SensitiveFieldsByCollection for the struct's collection: this
	// wire name carries secret material. The policy still decides whether
	// the field is exposed at all; where it is, the compiler marks the
	// attribute Sensitive from this rather than from a hand-set flag.
	Sensitive bool `json:"sensitive,omitempty"`

	// GoName and Pointer are recorded here because this is the only step that
	// reads the Go struct -- downstream sees JSON, which has neither. GoName
	// doesn't follow from the wire name by any rule (key->Key, ttl->Ttl,
	// record_type->RecordType); Pointer isn't derivable from the type or from
	// `omitempty` either.
	GoName  string `json:"go_name,omitempty"`
	Pointer bool   `json:"pointer,omitempty"`

	// Constraint carries the controller's own validation facts for this
	// field, copied verbatim from unifi.FieldConstraints / settings.FieldConstraints.
	Constraint *fieldConstraint `json:"constraint,omitempty"`

	// Lifecycle is unifi.FieldLifecycle's entry for this field's dotted wire
	// path, copied verbatim: present only when some release the SDK serves
	// does not define the field.
	Lifecycle *lifecycle `json:"lifecycle,omitempty"`
	// EmbeddedFrom names the embedded struct the SDK promotes this field
	// from, such as the BaseSetting every settings section embeds: the
	// shared envelope, not the type's own content.
	EmbeddedFrom string `json:"embedded_from,omitempty"`
	// Envelope is set where the SDK's wire contract marks the field part of
	// the document envelope (_id, site_id, the attr_* flags) of a generated
	// resource type, rather than the resource's own content.
	Envelope bool `json:"envelope,omitempty"`
}

// stringList collects a flag given more than once, in the order given, because
// which struct leads is a fact the order carries.
type stringList []string

func (l *stringList) String() string { return strings.Join(*l, ",") }

func (l *stringList) Set(value string) error {
	*l = append(*l, value)
	return nil
}

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("sdk-bootstrap", flag.ContinueOnError)
	flags.SetOutput(stderr)
	pkgPath := flags.String("package", "", "SDK package to resolve")
	var structNames stringList
	flags.Var(&structNames, "struct",
		"SDK struct the resource operates on; repeat for a surface that projects several, "+
			"the first being the one the surface leads with")
	resource := flags.String("resource", "", "Terraform resource name")
	output := flags.String("output", "", "file to write")
	behaviorOutput := flags.String("behavior-output", "",
		"copy the SDK's measured-behaviour artifacts, one per release it serves, wrapped with "+
			"their source, to this file instead of deriving a struct bootstrap")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *behaviorOutput != "" {
		// The behaviour artifact is a module-level fact; a struct, resource or
		// output flag alongside it would name work this mode never does.
		if len(structNames) != 0 || *resource != "" || *output != "" {
			fmt.Fprintln(stderr, "behavior-output stands alone: struct, resource and output do not apply to it")
			return 2
		}
		if *pkgPath == "" {
			fmt.Fprintln(stderr, "package is required")
			return 2
		}
		source, moduleDir, err := resolveSDKModule(*pkgPath)
		if err != nil {
			fmt.Fprintf(stderr, "resolve the SDK module: %v\n", err)
			return 1
		}
		// The release table comes from the same module go list resolved: this
		// tool builds against the go.mod that pins it.
		releases := make([]releaseArtifact, 0, len(unifi.BehaviorByRelease))
		for _, release := range unifi.BehaviorByRelease {
			releases = append(releases, releaseArtifact{
				Release:     release.Release,
				Artifact:    release.Artifact,
				UISendsWhen: release.UISendsWhen,
				ReadOnly:    release.ReadOnly,
			})
		}
		contract, err := loadSchemaResources()
		if err != nil {
			fmt.Fprintf(stderr, "read the SDK's wire contract: %v\n", err)
			return 1
		}
		if err := writeBehaviorArtifact(source, moduleDir, releases, contract.sdkTypeWires(), *behaviorOutput); err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		return 0
	}
	if *pkgPath == "" || len(structNames) == 0 || *resource == "" || *output == "" {
		fmt.Fprintln(stderr, "package, struct, resource and output are required")
		return 2
	}

	fset := token.NewFileSet()
	// The source importer can return a package whose transitively-reached
	// imports have incomplete scopes, so a lookup of a symbol defined in one
	// of those would silently miss. That does not bite here: we import the
	// target package directly as the root and only Lookup in its own
	// Scope() below -- never a symbol from a package reached through it.
	// Checked deliberately; do not "simplify" the lookups to cross packages.
	pkg, err := importer.ForCompiler(fset, "source", nil).Import(*pkgPath)
	if err != nil {
		fmt.Fprintf(stderr, "import %s: %v\n", *pkgPath, err)
		return 1
	}
	names, err := loadSchemaResources()
	if err != nil {
		fmt.Fprintf(stderr, "read the SDK's wire contract: %v\n", err)
		return 1
	}
	// Each struct's own declaration -- not the whole file it's declared in,
	// which the struct doesn't own, and not a filename guessed from the
	// resource, which can differ from where the type actually lives.
	declared := make([][]byte, 0, len(structNames))
	structures := make([]*types.Struct, 0, len(structNames))
	collections := make([]string, 0, len(structNames))
	seen := map[string]bool{}
	for _, name := range structNames {
		if seen[name] {
			fmt.Fprintf(stderr, "struct %s named twice; a field would then be observed twice\n", name)
			return 2
		}
		seen[name] = true
		object := pkg.Scope().Lookup(name)
		if object == nil {
			fmt.Fprintf(stderr, "%s defines no %s\n", *pkgPath, name)
			return 1
		}
		structure, ok := object.Type().Underlying().(*types.Struct)
		if !ok {
			fmt.Fprintf(stderr, "%s.%s is not a struct\n", *pkgPath, name)
			return 1
		}
		declaration, err := declarationBytes(fset.Position(object.Pos()).Filename, name)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		rest, err := structCollection(*pkgPath, fset.Position(object.Pos()).Filename)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		collection, err := resolveCollection(name, names.entry(*pkgPath, name).Collection, rest)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		declared = append(declared, declaration)
		structures = append(structures, structure)
		collections = append(collections, collection)
	}
	// A single struct digests exactly as before, keeping every existing
	// bootstrap's digest bound; several digest names and files together, so reordering moves it.
	sum := sha256.Sum256(declared[0])
	if len(declared) > 1 {
		hash := sha256.New()
		for index, contents := range declared {
			hash.Write([]byte(structNames[index]))
			hash.Write([]byte{0})
			hash.Write(contents)
		}
		copy(sum[:], hash.Sum(nil))
	}

	source, _, err := resolveSDKModule(*pkgPath)
	if err != nil {
		fmt.Fprintf(stderr, "resolve the SDK module: %v\n", err)
		return 1
	}
	source.SpecificationSHA256 = hex.EncodeToString(sum[:])
	// Gated on *pkgPath, not global: see newSDKConstraints for why an
	// ungated settings.FieldConstraints fallback would be ambiguous for a
	// non-settings invocation.
	lookup := newSDKConstraints(*pkgPath)
	walkStruct := func(index int) (string, *lifecycle, []field) {
		schemaResource, lifecycles, own := structFacts(names, *pkgPath, structNames[index])
		w := walker{
			lookup:     lookup,
			sensitive:  sensitiveLeaves(collections[index]),
			lifecycles: lifecycles,
			envelope:   names.entry(*pkgPath, structNames[index]).Envelope,
		}
		return schemaResource, own, w.walk(structures[index], structNames[index], "")
	}
	leadSchema, leadLifecycle, leadFields := walkStruct(0)
	document := bootstrapDocument{
		FormatVersion: 1,
		Source:        source,
		Resource: bootstrapResource{
			Name:           *resource,
			Struct:         structNames[0],
			Collection:     collections[0],
			SchemaResource: leadSchema,
			Lifecycle:      leadLifecycle,
			Fields:         leadFields,
		},
	}
	for index := range structures[1:] {
		schemaResource, own, fields := walkStruct(index + 1)
		document.Companions = append(document.Companions, bootstrapCompanion{
			Struct:         structNames[index+1],
			Collection:     collections[index+1],
			SchemaResource: schemaResource,
			Lifecycle:      own,
			Fields:         fields,
		})
	}

	encoded := new(strings.Builder)
	encoder := json.NewEncoder(encoded)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		fmt.Fprintf(stderr, "encode: %v\n", err)
		return 1
	}
	if err := os.WriteFile(*output, []byte(encoded.String()), 0o600); err != nil {
		fmt.Fprintf(stderr, "write %s: %v\n", *output, err)
		return 1
	}
	return 0
}

// walker carries what one struct's walk looks facts up in. lookup may be
// nil, which means no constraint is ever found (the structural tests use
// this). sensitive is the struct's collection's declared secret leaves (see
// sensitiveLeaves); it applies at every depth, since the SDK records a nested
// declaration by its leaf name. Nil means none. lifecycles is keyed by the
// dotted wire path from the walked type's root, which is why walk passes
// prefix down rather than each nested struct starting afresh.
type walker struct {
	lookup     constraintLookup
	sensitive  map[string]bool
	lifecycles fieldLifecycles
	// envelope is the walked type's envelope wires from the wire contract,
	// which marks only the type's own top level.
	envelope map[string]bool
}

// walk records each field's wire name and shape, sorted so the output does
// not depend on declaration order. goType is s's own Go type name, used as
// the constraint lookup key for s's direct fields; prefix is s's dotted path
// from the root, empty at the root.
func (w walker) walk(s *types.Struct, goType, prefix string) []field {
	lookup, sensitive := w.lookup, w.sensitive
	out := []field{}
	for index := range s.NumFields() {
		member := s.Field(index)
		name := jsonName(s.Tag(index))
		if name == "" {
			// An untagged embedded field promotes its members onto the wire
			// (what encoding/json does), so they must be walked into, not
			// skipped -- skipping would under-name fields with nothing to
			// report, since the compiler only checks names a bootstrap gives
			// it. A tagged embedded field is a named member, not a
			// promotion, and takes the ordinary path below.
			if member.Embedded() {
				if _, nested, nestedType := describe(member.Type()); nested != nil {
					for _, promoted := range w.walk(nested, nestedType, prefix) {
						if promoted.EmbeddedFrom == "" {
							promoted.EmbeddedFrom = nestedType
						}
						out = append(out, promoted)
					}
				}
			}
			continue
		}
		shape, nested, nestedType := describe(member.Type())
		// Pointer-ness is read BEFORE describe, which collapses a pointer to
		// its element -- that collapse is why the fact was being lost.
		_, isPointer := member.Type().(*types.Pointer)
		entry := field{
			Name:            name,
			Type:            shape,
			SecretCandidate: strings.HasPrefix(name, "x_"),
			Sensitive:       sensitive[name],
			GoName:          member.Name(),
			Pointer:         isPointer,
			Lifecycle:       w.lifecycles.at(prefix + name),
			Envelope:        prefix == "" && w.envelope[name],
		}
		if lookup != nil {
			if constraint, ok := lookup(goType, name); ok {
				entry.Constraint = constraintFromSDK(constraint)
			}
		}
		if nested != nil {
			// A nested struct's own fields are looked up under ITS type
			// name, not s's -- FieldConstraints is keyed per declaring struct.
			entry.Fields = w.walk(nested, nestedType, prefix+name+".")
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// describe reports a field's bootstrap shape, its nested struct (if it has
// one) to walk into, and that nested struct's own Go type name -- the
// constraint lookup key for its fields.
func describe(t types.Type) (string, *types.Struct, string) {
	switch shaped := t.(type) {
	case *types.Slice:
		inner, nested, nestedType := describe(shaped.Elem())
		return "array<" + inner + ">", nested, nestedType
	case *types.Pointer:
		return describe(shaped.Elem())
	case *types.Named:
		if structure, ok := shaped.Underlying().(*types.Struct); ok {
			return "object", structure, shaped.Obj().Name()
		}
		return describe(shaped.Underlying())
	case *types.Basic:
		switch shaped.Kind() {
		case types.Bool:
			return "bool", nil, ""
		case types.String:
			return "string", nil, ""
		case types.Float32, types.Float64:
			return "number", nil, ""
		default:
			return "int64", nil, ""
		}
	}
	return "unknown", nil, ""
}

func jsonName(tag string) string {
	value := reflect.StructTag(tag).Get("json")
	if value == "" || value == "-" {
		return ""
	}
	if comma := strings.Index(value, ","); comma >= 0 {
		value = value[:comma]
	}
	return value
}
