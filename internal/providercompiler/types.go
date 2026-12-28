package providercompiler

import (
	"encoding/json"
)

// SurfaceKind names which of the four Terraform surface shapes a policy
// compiles for.
type SurfaceKind string

const (
	ManagedResource SurfaceKind = "managed_resource"
	DataSource      SurfaceKind = "data_source"
	ListResource    SurfaceKind = "list_resource"
	Action          SurfaceKind = "action"
)

// managedSection is not a policy's own surface_kind -- no policy declares
// it -- but the mapping report for one grouping, seen in isolation, needs a
// value that says so rather than borrowing the surface's.
const managedSection SurfaceKind = "managed_section"

// CompileInput contains the immutable structural source and provider policy
// used for one compiler run.
type CompileInput struct {
	Bootstrap []byte
	Policy    []byte
	// Behavior is the SDK's measured-behaviour artifact, in the wrapper
	// cmd/sdk-bootstrap writes to bootstrap/behavior.json. Optional: empty
	// means no behaviour derivation. When present, measured facts are
	// derived into the specification (today: required_on_create) rather
	// than hand-transcribed into policy.
	Behavior []byte
	// MappingReports are the committed mapping reports of the generated
	// surfaces, keyed by file name. Optional. The one-writer rule reads
	// their shared_writes to learn which attributes elsewhere already write
	// a value this surface's fields would also change; the compiled
	// surface's own report is skipped.
	MappingReports map[string][]byte
}

// Result contains the deterministic artifacts produced by one compiler run.
type Result struct {
	ProviderCodeSpec []byte
	// Schema is the Go source of the surface's schema package SchemaPackage,
	// file SchemaFile. All three are empty for a list resource.
	SchemaPackage string
	SchemaFile    string
	Schema        []byte
	MappingReport []byte
	// GroupingMappingReports holds one mapping report per declared grouping,
	// keyed by the grouping's terraform_name -- a Composite section's own
	// mapping.json is one of these, generated instead of hand-written. Nil
	// when the surface declares no groupings.
	GroupingMappingReports map[string][]byte
	// Surface is this policy's entries in the surface package, nil where the
	// policy declares no controller block.
	Surface []SurfaceResource
	// Notices are compiler observations worth a human seeing but not worth
	// refusing the compile over -- e.g. a pattern the compiler could not
	// derive a validator from because an existing hand validator already
	// covers the field. main.go prints each to stderr so a plain go
	// generate run, and CI logs, carry them without grepping the
	// compiler's source.
	Notices []string
}

type bootstrap struct {
	FormatVersion int             `json:"format_version"`
	Source        bootstrapSource `json:"source"`
	Resource      bootstrapSchema `json:"resource"`
	// Companions are the further SDK structs a surface projects. The lead
	// stays in Resource, not the first companion, since the surface's
	// identity, baseline key and conversion file all follow the lead.
	Companions []bootstrapCompanion `json:"companions,omitempty"`
}

// bootstrapCompanion is one further observed struct, named by its GO TYPE.
// There is no resource name for it; the policy qualifies a field by this name.
type bootstrapCompanion struct {
	Struct string `json:"struct"`
	// Collection is the companion's own controller collection; see
	// bootstrapSchema.Collection. It need not be the lead's.
	Collection string `json:"collection,omitempty"`
	// SchemaResource and Lifecycle: see bootstrapSchema.
	SchemaResource string              `json:"schema_resource,omitempty"`
	Lifecycle      *bootstrapLifecycle `json:"lifecycle,omitempty"`
	Fields         []bootstrapField    `json:"fields"`
}

type bootstrapSource struct {
	Repository          string `json:"repository"`
	Version             string `json:"version,omitempty"`
	Commit              string `json:"commit"`
	SpecificationSHA256 string `json:"specification_sha256"`
}

type bootstrapSchema struct {
	Name string `json:"name"`
	// Struct is the lead SDK struct's Go type name. The behaviour artifact
	// keys the struct by SchemaResource where there is one (behaviorKey).
	// Old bootstraps predate it; behaviorRequiredWires refuses to guess when
	// it is empty and the artifact has writes to match.
	Struct string `json:"struct,omitempty"`
	// Collection is the controller collection the struct's records live in,
	// from go-unifi's wire contract or else its client's rest path -- the key
	// unifi.SensitiveFieldsByCollection is indexed by. Empty for a type
	// neither names, and on old bootstraps.
	Collection string `json:"collection,omitempty"`
	// SchemaResource is the SDK's own name for the struct, from its wire
	// contract: the key unifi.FieldLifecycle and the behaviour artifact use.
	// It differs from Struct for a settings section (Usg is SettingUsg).
	// Empty for a type the contract does not describe; behaviorKey then
	// falls back to Struct.
	SchemaResource string `json:"schema_resource,omitempty"`
	// Lifecycle is the SDK's FieldLifecycle entry for the type itself, set
	// when a release the SDK serves lacks the type entirely.
	Lifecycle *bootstrapLifecycle `json:"lifecycle,omitempty"`
	Fields    []bootstrapField    `json:"fields"`
}

// bootstrapLifecycle mirrors unifi.Lifecycle as cmd/sdk-bootstrap copies it:
// Since is the first release that defines the field, Until the first that no
// longer does, and an empty end reaches that end of the served range.
type bootstrapLifecycle struct {
	Since string `json:"since,omitempty"`
	Until string `json:"until,omitempty"`
}

type bootstrapField struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Fields carries the members of an object or array<object>: the observed
	// shape from the catalog, not policy. What each member becomes in
	// Terraform is still a policy decision.
	Fields []bootstrapField `json:"fields,omitempty"`
	// SecretCandidate is set by cmd/sdk-bootstrap for x_-prefixed SDK fields.
	SecretCandidate bool `json:"secret_candidate,omitempty"`
	// Sensitive is the controller's own verdict, set by cmd/sdk-bootstrap
	// where the field's leaf wire name is declared sensitive for its
	// struct's collection. Where the policy exposes the field, the emitted
	// attribute is marked Sensitive from this -- a hand-set flag on such a
	// field is refused as duplication (see deriveSensitive).
	Sensitive bool `json:"sensitive,omitempty"`
	// GoName and Pointer aren't derivable from the wire name or shape (see
	// cmd/sdk-bootstrap); the compiler decodes strictly, so both must be
	// declared here to survive decoding.
	GoName  string `json:"go_name,omitempty"`
	Pointer bool   `json:"pointer,omitempty"`
	// Constraint carries the SDK's validation facts for this field. Decoded
	// but not yet consumed -- the compiler ignores it until it derives OneOf
	// validators from it.
	Constraint *bootstrapFieldConstraint `json:"constraint,omitempty"`
	// Lifecycle is set when some release the SDK serves does not define the
	// field; see bootstrapLifecycle.
	Lifecycle *bootstrapLifecycle `json:"lifecycle,omitempty"`
	// EmbeddedFrom names the embedded SDK struct the field is promoted from
	// (BaseSetting, for every settings section): the shared envelope.
	EmbeddedFrom string `json:"embedded_from,omitempty"`
	// Envelope is set where go-unifi's wire contract marks the field part of
	// a resource type's document envelope (_id, site_id, the attr_* flags).
	Envelope bool `json:"envelope,omitempty"`
}

// bootstrapFieldConstraint mirrors cmd/sdk-bootstrap's own wire shape for
// unifi.FieldConstraint / settings.FieldConstraint, copied verbatim.
type bootstrapFieldConstraint struct {
	Values      []string `json:"values,omitempty"`
	Int64Values []int64  `json:"int64_values,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Min         int64    `json:"min,omitempty"`
	Max         int64    `json:"max,omitempty"`
	HasBounds   bool     `json:"has_bounds,omitempty"`
	MinLength   int64    `json:"min_length,omitempty"`
	MaxLength   int64    `json:"max_length,omitempty"`
	HasLength   bool     `json:"has_length,omitempty"`
}

type policy struct {
	FormatVersion             int                `json:"format_version"`
	SurfaceKind               SurfaceKind        `json:"surface_kind"`
	Resource                  string             `json:"resource"`
	GeneratorName             string             `json:"generator_name"`
	SourceSpecificationSHA256 string             `json:"source_specification_sha256"`
	Groupings                 []groupingPolicy   `json:"groupings,omitempty"`
	Flattenings               []flatteningPolicy `json:"flattenings,omitempty"`
	Claims                    []claimPolicy      `json:"claims,omitempty"`
	// ProviderFilledWires opts named required-on-create wires out of the
	// compiler's force-to-Required rule; see providerFilledWire.
	ProviderFilledWires []providerFilledWire `json:"provider_filled_wires,omitempty"`
	Description         string               `json:"description"`
	Fields              []fieldPolicy        `json:"fields"`
	// Omitted is a compact form of a bare omitted field: one with no
	// disposition beyond "omitted" itself -- no attribute, no semantic_id, no
	// nested fields, nothing an object form would carry that this would
	// lose. Each entry is a structural name, qualified as "Struct.field" for
	// a companion or bare for the lead, exactly as qualifyField renders one.
	// expandOmittedFields folds these into Fields before anything else reads
	// it, so every check downstream sees one shape regardless of which form
	// named the field.
	Omitted       []string              `json:"omitted,omitempty"`
	ProviderOwned []providerOwnedPolicy `json:"provider_owned"`
	// Branch names the discriminator values every object the surface writes
	// carries ({"purpose": "vpn-client", "vpn_type": "wireguard-client"}), as
	// its descriptor sets them. It ties a surface over a polymorphic SDK type
	// to the branches go-unifi publishes facts for; see checkSurfaceBranch.
	Branch map[string]string `json:"branch,omitempty"`
	// Controller places the surface on the controller; see controllerPolicy.
	Controller *controllerPolicy `json:"controller,omitempty"`
}

type fieldPolicy struct {
	StructuralName string `json:"structural_name"`
	// StructuralSource names the SDK struct StructuralName belongs to, when
	// the surface projects more than one; empty means the lead struct. It's
	// per attribute rather than per group, since one group can span structs.
	StructuralSource string          `json:"structural_source,omitempty"`
	SemanticID       string          `json:"semantic_id,omitempty"`
	TerraformName    string          `json:"terraform_name"`
	TerraformType    string          `json:"terraform_type,omitempty"`
	Disposition      string          `json:"disposition"`
	Attribute        json.RawMessage `json:"attribute,omitempty"`
	// Fields holds the per-member decisions for an object or array<object>.
	// The catalog supplies the members; this supplies what each one becomes,
	// exactly as the top level does for scalars.
	Fields []fieldPolicy `json:"fields,omitempty"`
	// Invented records that this member corresponds to no observed field, and
	// requires a reason -- a flag is something set to pass a gate. An
	// invented member must also declare its own terraform_type, since there's
	// no observed field to take one from.
	Invented string `json:"invented,omitempty"`
	// Settability "derived" hands the attribute's disposition to the
	// compiler: Optional+Computed where go-unifi publishes evidence that the
	// controller takes a written value, Computed-only otherwise. The policy
	// then sets no computed_optional_required, plan_modifiers or default of
	// its own. See applyDerivedSettability.
	Settability string `json:"settability,omitempty"`
	// Wire names the controller fields behind an invented member.
	Wire []string `json:"wire,omitempty"`
	// ElementKey names the member that identifies an element of a collection.
	ElementKey string `json:"element_key,omitempty"`
}

// groupingPolicy declares a nested Terraform attribute invented over flat
// SDK fields, with no SDK struct behind it. Every member still names a field
// the catalog observed, and the compiler proves each observed field is
// consumed exactly once across the whole policy.
//
// Path resolution has two cases, and they go opposite ways: under Fields the
// structural path extends (destination.ip_group_id -> destination.ip_group_id);
// under a grouping it resets to the member's flat field (dhcp_server.enabled
// -> dhcpd_enabled, not dhcp_server.dhcpd_enabled). The two look identical in
// a member's own JSON -- only its position in the policy says which applies.
type groupingPolicy struct {
	TerraformName string `json:"terraform_name"`
	// TerraformType is single_nested, list_nested or set_nested. As with
	// collections, the SDK cannot say whether order matters.
	TerraformType string          `json:"terraform_type"`
	Attribute     json.RawMessage `json:"attribute,omitempty"`
	Members       []groupedMember `json:"members"`
	// Wire names the fields a hand-written codec derives from the whole object.
	Wire []string `json:"wire,omitempty"`
}

// groupedMember is one member of a declared grouping.
type groupedMember struct {
	// StructuralName names the observed flat field this member consumes. It is
	// empty only for an invented member, which must say why.
	StructuralName string `json:"structural_name,omitempty"`
	// StructuralSource names the SDK struct StructuralName belongs to, when
	// the surface projects more than one; empty means the lead struct. It's
	// per attribute rather than per group, since one group can span structs.
	StructuralSource string          `json:"structural_source,omitempty"`
	TerraformName    string          `json:"terraform_name"`
	TerraformType    string          `json:"terraform_type,omitempty"`
	Disposition      string          `json:"disposition"`
	Attribute        json.RawMessage `json:"attribute,omitempty"`
	// Fields holds per-member decisions when the observed field this member
	// consumes is itself an object or array<object>, letting a grouping
	// nest instead of only consuming flat fields. Same member list and same
	// exhaustiveness rule as a top-level object field: every member of the
	// observed struct is classified or omitted, nothing dropped silently.
	Fields []fieldPolicy `json:"fields,omitempty"`
	// Invented records that this member corresponds to no observed field at
	// all, so the ledger doesn't report it as derived. The reason is
	// required, not a flag someone sets to pass a gate.
	Invented string `json:"invented,omitempty"`
	// Settability "derived" hands the member's disposition to the compiler,
	// as on a top-level field. See deriveSurfaceSettability.
	Settability string `json:"settability,omitempty"`
	// ElementMember names which member of an observed array<object> this
	// member presents, when the released attribute is a list of scalars over
	// an element the SDK models as a struct. Stated rather than derived from
	// "whichever member is not omitted", and cross-checked three ways against
	// the catalog: the member exists, it's the only one not omitted, and its
	// observed type matches the declared element type.
	ElementMember string `json:"element_member,omitempty"`
	// Wire is as on fieldPolicy.
	Wire []string `json:"wire,omitempty"`
}

// claimPolicy relates a set of schema members to a set of observed fields
// through a named pair of functions -- the one mechanism for every relation
// that isn't one-to-one (a member naming one field, an invented member, or
// an omitted field are its degenerate 1x1/1x0/0x1 forms). It's declared
// here rather than on a member because the relation isn't a property of any
// one member: it can span one grouping, sibling groupings, or the top level.
//
// Every observed field and every schema member appears in exactly one
// claim, so two members that co-claim a field must be listed together under
// one named function, not asserted separately.
type claimPolicy struct {
	// TerraformMembers names the schema members by path: a top-level field by
	// its terraform_name, a grouping member as "grouping.member".
	TerraformMembers []string `json:"terraform_members"`
	// StructuralNames names the observed fields the claim consumes.
	StructuralNames []string `json:"structural_names"`
	// StructuralSource names the struct they all belong to, empty for the
	// lead. A claim whose fields span two structs has no surface for it.
	StructuralSource string `json:"structural_source,omitempty"`
	// Mapping names the two functions that relate them.
	Mapping *mappingFunctions `json:"mapping"`
	// Reason says why the relation is not one-to-one, in prose. Required
	// since the compiler can't check the relation itself.
	Reason string `json:"reason"`
}

// mappingFunctions names both directions of the relation between one
// Terraform attribute and the several observed fields behind it. Both
// halves are required, deliberately with no way to say "the same function,
// inverted": the two directions in this provider can be asymmetric (e.g.
// one direction compacts empty slots that the other clears positionally),
// so an inverse shortcut would silently misdescribe it.
//
// The functions are named, never inferred from field names: a rule guessed
// from a plausible-looking name has bound the wrong field before.
type mappingFunctions struct {
	// ToAPI builds the observed fields from the attribute's value. Required
	// on a surface that writes, and refused on one that doesn't -- a data
	// source never writes, so a to_api on one names a transform that can't
	// exist.
	ToAPI string `json:"to_api,omitempty"`
	// FromAPI builds the attribute's value from the observed fields.
	FromAPI string `json:"from_api"`
	// Kind says whether the named functions are the transform themselves or
	// merely contain it inline inside a larger conversion function -- two
	// different strengths of claim a reader can't tell apart from a name
	// alone. Required, and deliberately not defaulted.
	//
	//   dedicated  -- the function does this relation and nothing else.
	//   containing -- the relation is inline inside a larger function.
	Kind string `json:"kind"`
}

// mapping kinds. See mappingFunctions.Kind.
const (
	mappingDedicated  = "dedicated"
	mappingContaining = "containing"
)

// flatteningPolicy declares an observed nested struct whose members the
// provider presents as top-level Terraform attributes -- grouping inverted:
// a grouping invents a nested shape over flat fields, a flattening spreads
// an observed nested shape outward. Every member of the struct is either
// flattened or omitted, and each is consumed exactly once.
type flatteningPolicy struct {
	// StructuralName is the observed object field being spread.
	StructuralName string `json:"structural_name"`
	// StructuralSource names the struct it belongs to, empty for the lead.
	StructuralSource string            `json:"structural_source,omitempty"`
	Members          []flattenedMember `json:"members"`
}

// flattenedMember promotes one member of a nested struct to a top-level
// attribute. It carries the same decisions a top-level field policy does.
type flattenedMember struct {
	StructuralName string          `json:"structural_name"`
	TerraformName  string          `json:"terraform_name"`
	TerraformType  string          `json:"terraform_type,omitempty"`
	Disposition    string          `json:"disposition"`
	Attribute      json.RawMessage `json:"attribute,omitempty"`
}

// providerFilledWire opts one required-on-create wire out of the compiler's
// rule that a wire the controller refuses a create without is forced Required
// in the schema. The controller does refuse the create, but the provider
// supplies the wire itself -- the descriptor lists it in AlwaysWire and a
// BeforeSend fills a default -- so a config may legitimately omit it and the
// attribute stays user-optional. Named here, per wire and with a reason,
// rather than left as a silent gap: the wire is still required on the wire,
// and forcing it everywhere else must not stop, so the exception is declared
// where a reviewer can audit it against the descriptor.
type providerFilledWire struct {
	// StructuralName is the observed wire the opt-out names, keyed exactly as
	// a required_on_create wire is: bare for the lead struct.
	StructuralName string `json:"structural_name"`
	// StructuralSource names the struct it belongs to, empty for the lead.
	StructuralSource string `json:"structural_source,omitempty"`
	// Reason says how the provider fills the wire, in prose -- the descriptor
	// AlwaysWire entry and the BeforeSend that supplies the default. Required:
	// the compiler cannot check the fill itself, so a bare flag would assert
	// the exception with nothing behind it.
	Reason string `json:"reason"`
}

type providerOwnedPolicy struct {
	TerraformName string          `json:"terraform_name"`
	TerraformType string          `json:"terraform_type,omitempty"`
	Disposition   string          `json:"disposition"`
	Generated     bool            `json:"generated"`
	Attribute     json.RawMessage `json:"attribute,omitempty"`
	// Wire names the controller fields a hand-written codec stores this in.
	Wire []string `json:"wire,omitempty"`
	// ComplementOf names the attribute whose wire holds this set's complement.
	ComplementOf string `json:"complement_of,omitempty"`
}

// codeSpecification is the compiler's intermediate form of one surface, laid
// out like the Provider Code Specification; emitSchema renders it.
type codeSpecification struct {
	Version       string             `json:"version"`
	Provider      codeProvider       `json:"provider"`
	Resources     []codeResource     `json:"resources,omitempty"`
	DataSources   []codeDataSource   `json:"datasources,omitempty"`
	ListResources []codeListResource `json:"listresources,omitempty"`
	Actions       []codeAction       `json:"actions,omitempty"`
}

type codeProvider struct {
	Name string `json:"name"`
}

type codeResource struct {
	Name   string     `json:"name"`
	Schema codeSchema `json:"schema"`
}

type codeDataSource struct {
	Name   string     `json:"name"`
	Schema codeSchema `json:"schema"`
}

// codeListResource carries a list surface's config schema -- how a
// practitioner asks for a list, not what comes back. None of it derives
// from the SDK, so a list policy is entirely provider-owned.
type codeListResource struct {
	Name   string     `json:"name"`
	Schema codeSchema `json:"schema"`
}

// codeAction carries an action's schema, which is shaped like a resource's
// rather than like a list's.
type codeAction struct {
	Name   string     `json:"name"`
	Schema codeSchema `json:"schema"`
}

type codeSchema struct {
	Attributes []codeAttribute `json:"attributes"`
	// Blocks are a separate member of the specification, not a kind of
	// attribute; a surface that carries blocks must emit them here or lose
	// them entirely.
	Blocks              []codeAttribute `json:"blocks,omitempty"`
	MarkdownDescription string          `json:"markdown_description,omitempty"`
}

type codeAttribute struct {
	Name       string          `json:"name"`
	Type       string          `json:"-"`
	Definition json.RawMessage `json:"-"`
}

type mappingReport struct {
	FormatVersion int         `json:"format_version"`
	SurfaceKind   SurfaceKind `json:"surface_kind"`
	SurfaceName   string      `json:"surface_name"`
	Resource      string      `json:"resource"`
	// Collection is the LEAD struct's controller collection, copied from the
	// bootstrap so the conformance suite can key the surface into
	// unifi.SensitiveFieldsByCollection from committed bytes alone. A
	// companion's collection can differ (unifi_client projects user and
	// usergroup together); no companion carries a declared secret today, and
	// the suite would over-demand, loudly, if one ever did.
	Collection string `json:"collection,omitempty"`
	// SDKStruct is the lead struct's Go type name, copied from the bootstrap
	// for the same reason Collection is: the conformance suite keys
	// unifi.FieldConstraints by Go type, and committed bytes must carry
	// that key. Companion members carry structural_source in policy, so
	// only the lead needs recording here.
	SDKStruct string `json:"sdk_struct,omitempty"`
	// Branch is the policy's surface branch, copied so the descriptor emitter
	// can generate the discriminator values the surface writes from it.
	Branch        map[string]string      `json:"branch,omitempty"`
	Fields        []mappingField         `json:"fields"`
	ProviderOwned []providerOwnedMapping `json:"provider_owned"`
	// OmittedReasons counts Omitted by reason, so a reviewer sees at the top
	// of the report how much of the omission is explained and how much is
	// still unmeasured.
	OmittedReasons map[string]int `json:"omitted_reasons,omitempty"`
	// Omitted lists every observed field the surface does not expose, each
	// with the reason the compiler derived from what go-unifi publishes (see
	// deriveOmissionReason). The policy only lists what is omitted; the
	// reason is never typed by hand.
	Omitted []omittedMapping `json:"omitted,omitempty"`
	// ComputedOnly lists every attribute whose settability the compiler
	// derived as Computed-only, with the reason: go-unifi publishes no
	// evidence the controller takes a written value. Only the outermost such
	// attribute is listed; its members are Computed-only with it.
	ComputedOnly []omittedMapping `json:"computed_only,omitempty"`
	// SharedWrites lists the attributes this surface writes whose stored
	// value a published mirrors or side_effects fact names, so another
	// surface's compile can tell its field would be a second writer.
	SharedWrites []sharedWrite `json:"shared_writes,omitempty"`
	// UnmodelledTargets lists the targets of this surface's writes that name
	// a field go-unifi's definitions do not carry, so no surface writes them.
	UnmodelledTargets []unmodelledTarget `json:"unmodelled_targets,omitempty"`
}

type mappingField struct {
	StructuralName string `json:"structural_name"`
	TerraformName  string `json:"terraform_name"`
	StructuralType string `json:"structural_type"`
	TerraformType  string `json:"terraform_type"`
	Disposition    string `json:"disposition"`
	// SuppressEmptyWrite marks a field whose empty value the controller
	// refuses but clears on omission (the behaviour artifact's EMPTY-REJECTED
	// with OMIT-CLEARS). The descriptor emitter turns it into a WriteWhen that
	// omits "" rather than sending it. Derived from the artifact, never
	// hand-set in policy.
	SuppressEmptyWrite bool `json:"suppress_empty_write,omitempty"`
	// ProviderFillsRequiredWire marks a managed attribute whose wire the
	// artifact measured required on create but whose policy opts it out of the
	// force-to-Required rule (see providerFilledWire): the provider supplies
	// the wire, so the attribute stays user-optional. The behaviour-agreement
	// suite reads this to know the attribute is deliberately not Required.
	ProviderFillsRequiredWire bool `json:"provider_fills_required_wire,omitempty"`
	// ConditionalOmitWrite marks a field whose omit disposition varies by a
	// sibling discriminator (the artifact's OMIT-VARIES-BY-TYPE flat verdict,
	// resolved through empty_when). The descriptor emitter turns it into a
	// WriteWhen that omits the field when the discriminator holds one of the
	// named values and sends it otherwise. Derived from the artifact, never
	// hand-set in policy.
	ConditionalOmitWrite *conditionalOmitWire `json:"conditional_omit_write,omitempty"`
}

type providerOwnedMapping struct {
	TerraformName string `json:"terraform_name"`
	TerraformType string `json:"terraform_type,omitempty"`
	Disposition   string `json:"disposition"`
	Generated     bool   `json:"generated"`
}
