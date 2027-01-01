package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

type schemaSnapshotFact struct {
	Kind            string   `json:"kind"`
	Type            string   `json:"type,omitempty"`
	NestingMode     string   `json:"nesting_mode,omitempty"`
	Required        bool     `json:"required,omitempty"`
	Optional        bool     `json:"optional,omitempty"`
	Computed        bool     `json:"computed,omitempty"`
	Sensitive       bool     `json:"sensitive,omitempty"`
	WriteOnly       bool     `json:"write_only,omitempty"`
	Description     string   `json:"description,omitempty"`
	DescriptionKind string   `json:"description_kind,omitempty"`
	Deprecation     string   `json:"deprecation_message,omitempty"`
	Default         string   `json:"default,omitempty"`
	PlanModifiers   []string `json:"plan_modifiers,omitempty"`
	Validators      []string `json:"validators,omitempty"`
	CustomType      string   `json:"custom_type,omitempty"`
}

type schemaSnapshotSurface struct {
	Version         int64                         `json:"version"`
	Description     string                        `json:"description,omitempty"`
	DescriptionKind string                        `json:"description_kind,omitempty"`
	Deprecation     string                        `json:"deprecation_message,omitempty"`
	Attributes      map[string]schemaSnapshotFact `json:"attributes,omitempty"`
}

type providerSchemaSnapshot struct {
	Resources map[string]schemaSnapshotSurface `json:"resources"`
}

// buildSchemaSnapshot serves every resource the provider registers and projects
// each into a schemaSnapshotSurface for lifecycle and validator tests.
func buildSchemaSnapshot(ctx context.Context, t *testing.T) providerSchemaSnapshot {
	t.Helper()
	snap := providerSchemaSnapshot{
		Resources: map[string]schemaSnapshotSurface{},
	}

	for _, newResource := range (&unifiProvider{}).Resources(ctx) {
		res := newResource()

		var meta resource.MetadataResponse
		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "unifi"}, &meta)

		var got resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &got)
		if got.Diagnostics.HasError() {
			t.Fatalf("schema for %s: %v", meta.TypeName, got.Diagnostics)
		}

		attrs := snapshotResourceAttributes(ctx, t, got.Schema.Attributes, "")
		for path, fact := range snapshotResourceBlocks(ctx, t, got.Schema.Blocks, "") {
			attrs[path] = fact
		}

		descKind, desc := surfaceDescription(got.Schema.Description, got.Schema.MarkdownDescription)
		snap.Resources[meta.TypeName] = schemaSnapshotSurface{
			Version:         got.Schema.GetVersion(),
			Description:     desc,
			DescriptionKind: descKind,
			Deprecation:     got.Schema.DeprecationMessage,
			Attributes:      attrs,
		}
	}

	return snap
}

func surfaceDescription(plain, markdown string) (kind, description string) {
	if markdown != "" {
		return "markdown", markdown
	}
	return "plain", plain
}

type snapshotAttribute interface {
	IsRequired() bool
	IsOptional() bool
	IsComputed() bool
	IsSensitive() bool
	IsWriteOnly() bool
	GetDescription() string
	GetMarkdownDescription() string
	GetDeprecationMessage() string
	GetType() attr.Type
}

type snapshotBlock interface {
	GetDescription() string
	GetMarkdownDescription() string
	GetDeprecationMessage() string
}

func commonAttributeFact(ctx context.Context, a snapshotAttribute) schemaSnapshotFact {
	fact := schemaSnapshotFact{
		Kind:        "attribute",
		Required:    a.IsRequired(),
		Optional:    a.IsOptional(),
		Computed:    a.IsComputed(),
		Sensitive:   a.IsSensitive(),
		WriteOnly:   a.IsWriteOnly(),
		Deprecation: a.GetDeprecationMessage(),
	}
	fact.DescriptionKind, fact.Description = surfaceDescription(a.GetDescription(), a.GetMarkdownDescription())
	fact.Default, fact.PlanModifiers, fact.Validators, fact.CustomType = behaviourFields(ctx, a)
	return fact
}

func commonBlockFact(ctx context.Context, nestingMode string, b snapshotBlock) schemaSnapshotFact {
	fact := schemaSnapshotFact{
		Kind:        "block",
		NestingMode: nestingMode,
		Deprecation: b.GetDeprecationMessage(),
	}
	fact.DescriptionKind, fact.Description = surfaceDescription(b.GetDescription(), b.GetMarkdownDescription())
	_, fact.PlanModifiers, fact.Validators, _ = behaviourFields(ctx, b)
	return fact
}

func behaviourFields(ctx context.Context, attribute any) (def string, mods, validators []string, customType string) {
	value := reflect.ValueOf(attribute)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return "", nil, nil, ""
	}

	if found := value.FieldByName("Default"); found.IsValid() && found.Kind() == reflect.Interface && !found.IsNil() {
		def = behaviourDescription(ctx, found.Interface())
	}
	if found := value.FieldByName("PlanModifiers"); found.IsValid() && found.Kind() == reflect.Slice {
		for i := range found.Len() {
			mods = append(mods, behaviourDescription(ctx, found.Index(i).Interface()))
		}
	}
	if found := value.FieldByName("Validators"); found.IsValid() && found.Kind() == reflect.Slice {
		for i := range found.Len() {
			validators = append(validators, behaviourDescription(ctx, found.Index(i).Interface()))
		}
	}
	if found := value.FieldByName("CustomType"); found.IsValid() && found.Kind() == reflect.Interface && !found.IsNil() {
		customType = behaviourDescription(ctx, found.Interface())
	}
	return def, mods, validators, customType
}

func behaviourDescription(ctx context.Context, behaviour any) string {
	description := "<carries no description>"
	if describer, ok := behaviour.(interface{ Description(context.Context) string }); ok {
		description = describer.Description(ctx)
	}
	return fmt.Sprintf("%T: %s", behaviour, description)
}

func snapshotResourceAttributes(
	ctx context.Context, t *testing.T, attrs map[string]rschema.Attribute, prefix string,
) map[string]schemaSnapshotFact {
	t.Helper()
	out := map[string]schemaSnapshotFact{}
	for name, a := range attrs {
		path := prefix + name
		fact := commonAttributeFact(ctx, a)

		var children map[string]rschema.Attribute
		switch nested := a.(type) {
		case rschema.SingleNestedAttribute:
			fact.NestingMode, children = "single", nested.Attributes
		case rschema.ListNestedAttribute:
			fact.NestingMode, children = "list", nested.NestedObject.Attributes
		case rschema.SetNestedAttribute:
			fact.NestingMode, children = "set", nested.NestedObject.Attributes
		case rschema.MapNestedAttribute:
			fact.NestingMode, children = "map", nested.NestedObject.Attributes
		}

		if fact.NestingMode != "" {
			out[path] = fact
			for k, v := range snapshotResourceAttributes(ctx, t, children, path+".") {
				out[k] = v
			}
			continue
		}

		encoded, err := json.Marshal(a.GetType().TerraformType(ctx))
		if err != nil {
			t.Fatalf("attribute %q: marshal terraform type: %v", path, err)
		}
		fact.Type = string(encoded)
		out[path] = fact
	}
	return out
}

func snapshotResourceBlocks(
	ctx context.Context, t *testing.T, blocks map[string]rschema.Block, prefix string,
) map[string]schemaSnapshotFact {
	t.Helper()
	out := map[string]schemaSnapshotFact{}
	for name, block := range blocks {
		path := prefix + name

		var nestingMode string
		var attributes map[string]rschema.Attribute
		var nested map[string]rschema.Block
		switch shaped := block.(type) {
		case rschema.ListNestedBlock:
			nestingMode = "list"
			attributes, nested = shaped.NestedObject.Attributes, shaped.NestedObject.Blocks
		case rschema.SetNestedBlock:
			nestingMode = "set"
			attributes, nested = shaped.NestedObject.Attributes, shaped.NestedObject.Blocks
		case rschema.SingleNestedBlock:
			nestingMode = "single"
			attributes, nested = shaped.Attributes, shaped.Blocks
		default:
			t.Fatalf("block %q has unhandled type %T", path, block)
		}

		out[path] = commonBlockFact(ctx, nestingMode, block)
		for k, v := range snapshotResourceAttributes(ctx, t, attributes, path+".") {
			out[k] = v
		}
		for k, v := range snapshotResourceBlocks(ctx, t, nested, path+".") {
			out[k] = v
		}
	}
	return out
}
