package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// cloudTemplateValues has the member list every go-unifi <Type>CloudTemplate
// struct shares, in the same order, so each converts to it directly. A
// struct that gains or loses a member stops converting and fails the build.
type cloudTemplateValues struct {
	AllowOverrides  *bool
	ConfigID        *string
	Detached        *bool
	OrchestrationID *string
	Order           *int64
	OrganizationID  *string
	RevisionID      *string
	TemplateID      *string
}

// cloudTemplateModel has the member list of every generated
// <surface>CloudTemplateModel, so each converts from it directly. It carries
// no tfsdk tags: conversion ignores them, and an untagged struct is no
// candidate model for the schema-model agreement check.
type cloudTemplateModel struct {
	AllowOverrides  types.Bool
	ConfigID        types.String
	Detached        types.Bool
	OrchestrationID types.String
	Order           types.Int64
	OrganizationID  types.String
	RevisionID      types.String
	TemplateID      types.String
}

// cloudTemplateModelOf decodes a surface's cloud_template. The attribute is
// Computed-only, so each descriptor wraps its field in ReadOnly and nothing
// ever encodes one. An empty string reads as null.
func cloudTemplateModelOf(v cloudTemplateValues) cloudTemplateModel {
	return cloudTemplateModel{
		AllowOverrides:  types.BoolValue(util.OrZero(v.AllowOverrides)),
		ConfigID:        util.StringValueOrNull(v.ConfigID),
		Detached:        types.BoolValue(util.OrZero(v.Detached)),
		OrchestrationID: util.StringValueOrNull(v.OrchestrationID),
		Order:           types.Int64PointerValue(v.Order),
		OrganizationID:  util.StringValueOrNull(v.OrganizationID),
		RevisionID:      util.StringValueOrNull(v.RevisionID),
		TemplateID:      util.StringValueOrNull(v.TemplateID),
	}
}

// cloudTemplateAttrTypes types cloud_template on a surface whose nested
// models are hand-declared rather than emitted.
var cloudTemplateAttrTypes = map[string]attr.Type{
	"allow_overrides":  types.BoolType,
	"config_id":        types.StringType,
	"detached":         types.BoolType,
	"orchestration_id": types.StringType,
	"order":            types.Int64Type,
	"organization_id":  types.StringType,
	"revision_id":      types.StringType,
	"template_id":      types.StringType,
}

// cloudTemplateObject is cloudTemplateModelOf for a surface with no emitted
// model to convert to.
func cloudTemplateObject(v cloudTemplateValues) (types.Object, diag.Diagnostics) {
	m := cloudTemplateModelOf(v)
	return types.ObjectValue(cloudTemplateAttrTypes, map[string]attr.Value{
		"allow_overrides":  m.AllowOverrides,
		"config_id":        m.ConfigID,
		"detached":         m.Detached,
		"orchestration_id": m.OrchestrationID,
		"order":            m.Order,
		"organization_id":  m.OrganizationID,
		"revision_id":      m.RevisionID,
		"template_id":      m.TemplateID,
	})
}

// cloudTemplateObjectOrNull reads a data source's cloud_template, null when
// the controller sent none.
func cloudTemplateObjectOrNull(v *cloudTemplateValues) (types.Object, diag.Diagnostics) {
	if v == nil {
		return types.ObjectNull(cloudTemplateAttrTypes), nil
	}
	return cloudTemplateObject(*v)
}

// cloudTemplateField returns the read-only ObjectField for a resource's
// cloud_template attribute.
func cloudTemplateField[M, S, E any](
	model func(*M) *types.Object,
	sdk func(*S) **E,
	toValues func(E) cloudTemplateValues,
) resourcekit.Field[M, S] {
	return resourcekit.ReadOnly[M, S](resourcekit.ObjectField[M, S, E]{
		Wire:      "cloud_template",
		Model:     model,
		SDK:       sdk,
		AttrTypes: cloudTemplateAttrTypes,
		Encode:    func(context.Context, types.Object) (*E, diag.Diagnostics) { return nil, nil },
		Decode: func(_ context.Context, e *E) (types.Object, diag.Diagnostics) {
			return cloudTemplateObject(toValues(*e))
		},
		Elide: resourcekit.KeepZero,
	})
}
