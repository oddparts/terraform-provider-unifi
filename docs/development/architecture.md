# Provider architecture

This document covers the shared resource engine (`internal/resourcekit`, "the
kit"), the per-surface descriptors that configure it, how the schema packages
those descriptors depend on are generated, and the checks that keep the whole
thing honest in CI. It assumes you read Go and know the Terraform plugin
framework's Create/Read/Update/Delete shape, but not that you have seen this
repository before.

[where-facts-come-from.md](where-facts-come-from.md) says where every
attribute and behaviour fact comes from and gives the rules for changing them.
To add support for a new controller release, follow the playbook in
[new-controller.md](new-controller.md) instead. This document is the reference
for what the pieces are and why they have the shape they have.

## The problem the kit solves

Before the kit, every managed resource was a hand-written Go file implementing
`resource.Resource` directly: read the plan, resolve a timeout, resolve the
site, call the SDK client, write the state back, handle import. Most of each
file repeated boilerplate that every other resource also wrote.

`internal/resourcekit` holds that boilerplate once. A managed resource is now
a `Spec[M, S]` (model type `M`, SDK struct type `S`) plus a `Backend[S]` bound
to a real client, wired into `resourcekit.Resource[M, S]`, which implements
`resource.Resource` generically. A surface author writes the list of `Field`s
that map `M`'s attributes onto `S`'s, plus whatever custom fields and backend closures
that surface needs.

Every one of the provider's 34 managed resources is kit-served. Thirty-three
embed `resourcekit.Resource[M, S]`; one of them, `unifi_account`, does so by
embedding `radius_user`'s kit resource instead of declaring its own. The
thirty-fourth, `unifi_setting`, embeds `resourcekit.Composite[M]` instead,
because it is one Terraform resource over many controller documents. Each of
its sections is a `Section[M]` (in practice a `SpecSection` wrapping that
section's own `Spec`/`Backend` pair), and `Composite` drives every section
through that interface on one apply. No hand-written `resource.Resource`
implementation remains in the provider.

## Spec and Backend: the two halves of a resource

A kit-served resource is composed from two generic structs, both in
`internal/resourcekit/resource.go`:

- **`Backend[S]`** is the SDK client's reads and its delete, reached through
  closures instead of an interface the SDK would have to satisfy. `Read`,
  `ReadByName`, `Delete` and `List` are bound to real methods on
  `*unifi.ApiClient` (`client.GetDNSRecord` and so on), and `GetID` reads the
  object's identity. The method names are the one part of a resource the
  mapping artifact does not carry. Binding them as closures means a wrong or
  renamed method fails at compile time, in the file that got it wrong.

- **`Spec[M, S]`** is everything about one resource that varies: its type
  name, its `Field` list, its `Patch`, its hooks, and the accessors for the three
  attributes every managed surface carries but no policy declares as a field
  (`ID`, `Site`, `Timeouts`). These are closures for the same reason
  `Backend`'s methods are: an interface with setters needs pointer receivers,
  which would force a second type parameter through every generic signature
  in the package. A closure costs three lines per resource and is checked the
  same way the fields are.

`Spec.Patch` is the write half: a `PatchBackend[M, S, P]` over the SDK's typed
patch `P` for this object, with one function for a create and one for an
update. See "The write model" below.

## Field: the mapping unit

Every attribute a descriptor maps implements `Field[M, S]`:

```go
type Field[M any, S any] interface {
    WireName() string
    ToSDK(ctx context.Context, model *M, sdk *S) diag.Diagnostics
    ToModel(ctx context.Context, sdk *S, model *M) diag.Diagnostics
    SetInPlan(plan *M) bool
}
```

`Patched` and `PatchedSlice` wrap a kind into a `PatchField`, which writes
itself into the SDK patch. `SetInPlan` decides whether it does, because a
create and an update share one concept: *presence*. Both send only the
attributes the plan set. On a create everything else takes a controller
default, and on an update it keeps the controller's current value.

Every field kind is a small closure-based struct, not a shared kind driven by
reflection or struct tags. The easier option was rejected on purpose: the
plugin framework will decode a plan into a `types.Object` and let the mapping
be a table of strings, but that moves a field's type and name from the
compiler to runtime, in the one place a wrong mapping should be least
survivable. A closure that reaches an SDK struct field is checked when the
descriptor is built (a wrong field name does not compile), where a
string-keyed reflection map would fail, if at all, on the first live read.

### What a zero means: `ElideZero`

Many fields carry an `Elide ElideZero`, which decides what an all-zero read
from the controller means. An optional attribute the practitioner never set
comes back from the controller as a Go zero value (`""`, `0`, an empty slice),
and on the wire it looks the same as a zero the practitioner supplied.
`NullZero` treats that zero as absence (null in state, matching a
configuration that never mentioned the attribute); `KeepZero` treats it as a
real value (required attributes, and attributes with a static default).
Getting this wrong produces either a permanent diff (a zero the practitioner
never asked for keeps reappearing) or a silently discarded configuration (a
real zero reads back as null). The generated schema carries the fact this
decision derives from, `computed_optional_required`, so `ElideProblems` (see
"The validation story") can check a descriptor's claim against the schema
instead of trusting the author to have transcribed it correctly.

## Field kinds

Each kind below exists because the others could not express one surface's SDK
shape. They live in `internal/resourcekit/field.go`, `conditional_field.go`,
`object_field.go`, and `patch_custom.go`.

**Scalars**: `StringField`, `BoolField`, `Int64Field` map a plain Terraform
scalar to a plain Go scalar. `BoolField` has no `Elide` on purpose: a `false`
read back from the controller is a value, not an absence, so nulling it on zero
would fight a configuration that legitimately set it. `StringField` and
`BoolField` accept a `WriteWhen` predicate that keeps the field off the wire
under some other attribute's condition. `Int64Field` has neither: it is `Wire`,
`Model`, `SDK` and `Elide`, and an integer wire that needs a condition takes
`Int64PtrField`'s three states or a custom field instead. `StringField` also
carries `ReadDefault`, the value the model takes when the controller reports
the attribute empty. A list reads its objects through the same fields, so it
sees the same default.

**Pointer scalars**: `Int64PtrField` and `BoolPtrField` map to `*int64` /
`*bool` on the SDK side, for a field where the SDK itself distinguishes three
states (absent, present-and-zero, present-and-set) that a plain scalar cannot
represent. `Int64PtrField` also carries `OmitZero`, a *write* rule distinct
from `Elide`'s *read* rule. Some controller fields reject a literal zero
outright (a DH-group enum, a route distance), so a field that opts into
`OmitZero` sends nothing instead of a pointer to zero, including for an
*unknown* plan value that would otherwise collapse to the same zero pointer.

**Durations**: `DurationField` and `DurationPtrField` map a
`timetypes.GoDuration` string to an integer count of some unit (typically
seconds) through the shared conversion in `unifi/util`. The unit is the one
fact no generated or policy artifact carries, so each field declares it.

**Collections**: `StringListField` and `StringSetField` map a Terraform list
or set of strings to a `[]string`; `Int64ListField` does the same over
`[]int64`, for the handful of wires that carry a list of numbers. Lists and
sets are not interchangeable. A set is compared by membership, so a controller
returning group members in a different order than the practitioner wrote
produces no diff; rendering the same data as a list makes reordering a
permanent diff that nothing can suppress. When the model has no value, both
kinds explicitly allocate an empty slice instead of leaving it nil, because a
nil slice and an empty one serialize differently to the controller for a
field without `omitempty`: "absent" and "present but empty" are different
requests. `StringSetField` also accepts `KeepPrior`, for a set whose element
type carries semantic equality (MAC addresses, for instance) that the
framework's set membership check does not consult. Without it, the
controller's own spelling of a value silently overwrites the practitioner's
equivalent one, producing a diff nothing can settle.

**`ReadOnly[M, S](inner Field[M, S])`** wraps any field the controller owns:
read from the API and never sent. It is a
decorator instead of a per-kind flag, so read-only behaviour has one
implementation instead of one per kind, and a kind added later inherits it for
free.

**Custom string types**: `StringLikeField` and `StringLikePtrField` map any
type satisfying `basetypes.StringValuable` (`iptypes.IPAddress`,
`hwtypes.MACAddress`, and similar) to a plain or pointer SDK string. Folding
these into `StringField` was rejected because they answer a different
question. `StringLikeField` still elides on the read side the way
`StringField` does, while `StringLikePtrField` treats a nil pointer *and* a
pointer to `""` as the same absence. Some controller fields reject an empty
string outright, so `StringLikePtrField`'s `ToSDK` never produces one, which
leaves no third state for `Elide` to distinguish. `StringLikeField` also
carries `WriteWhen`, needed where an SDK accessor dispatches on a sibling
attribute (a route that is either an interface route or a next-hop route, and
only ever writes one of the two SDK fields).

**Nested objects backed by an SDK struct**: `ObjectField` (a single nested
object) and `ObjectListField` (a list of them) carry a `types.Object` /
`types.List` on the model side and a `*E` / `[]E` on the SDK side, where `E` is
a real generated SDK struct. The kind does not map the object's members
itself. The descriptor supplies `Encode`/`Decode` for that, for the same
reason top-level fields are individually typed instead of reflected: a nested
object's members need the same per-field judgment calls (elision,
pointer-vs-value, derived values) that top-level fields get. The kind *does*
provide a check no descriptor can perform on itself: `NestedProblems` walks
the SDK struct's own JSON tags and reports any member without `omitempty` that
the object's declared attribute types do not cover and the descriptor has not
explicitly named as `Unmodelled`. The nested object goes out
whole, so a write sends every member the model does not carry as that member's
Go zero, on every apply.

**Everything else**: `CustomField` is for a mapping no other kind expresses: a
model object whose members are several flat fields on the SDK type
(`vpn_client`'s `wireguard` spans ten members of `Network`), a member derived
from other attributes, or an answer that has to be read against what is
already known. Its `Write` sets members of the patch and its `Read` sets model
attributes. `Wires` names the members it covers, so the conformance checks
still see them. `Extend` adds a `Write` or `Read` to an ordinary field that
needs a little more.

**Secrets**: `SecretField` is a secret with a plain attribute and a write-only
one. Terraform nulls a write-only attribute in every plan it persists, so by
the time `Create` or `Update` runs, only the configuration still holds the
value. The field takes it from there and keeps it out of state.
(`vpn_client`'s `wireguard.private_key_wo` sits inside a nested object, so its
custom field does the same.)

## The write model

A create and an update each build one SDK patch. The kit starts from an empty
`P` and asks every `PatchField` to apply itself, handing it a `Change[M]`:

- `Config` is what the practitioner wrote, write-only values included.
- `Plan` has unknowns where the controller decides.
- `Prior` is the stored state, nil on create.
- `Next` is what the object should hold: the plan, with each unknown replaced
  by the prior value.
- `Prefetched` is the result of `Spec.Prefetch`.

A member no field sets is absent from the patch, and the SDK sends nothing for
it. For a controller endpoint that merges, that is the whole request. For one
that replaces the object, the SDK reads the stored object and applies the
patch to it before sending it back.

`PatchBackend.Create` gets the patch and the change. Most surfaces use
`CreateFrom`, which turns the patch into the SDK struct an ordinary create
takes. A surface whose create adopts an object the controller already holds
does its own: `unifi_device` patches hardware that exists before Terraform
names it, and `unifi_wan` patches the stored WAN when its POST answers that
one exists for the network group.

An attribute removed from the configuration is null in the plan and set in
state. What takes it off the controller differs by endpoint, so each `Patched`
field states it as a `Clear`: delete the key (an endpoint that replaces the
whole object), write the type's zero value, or write null. A field with none
sends nothing, because the controller refuses every one of them or nobody has
measured which it takes.

After a write, state holds what the controller answered. If a value the plan
set is not in the answer, the kit reads the object again, since an answer can
be partial. If the value is still missing, an update fails with an error that
names the attribute. A create warns instead, because an error would taint the
new object and the next apply would replace it.

`Received[M]` is the counterpart for reading: a field that needs more than the
answer gets the model as it was known (the plan after a write, the state on a
refresh, nothing for a list), whether this is an import or a write, and the
prefetch. `unifi_device`'s `port_override` is rebuilt from the managed port set
in state this way, not from every port the switch reports.

## Hooks

`Spec` has three hooks, all optional.

`Prefetch` runs once before a write or a read and hands its result to every
field. `port_profile` is why it exists. The practitioner declares which VLANs
*are* tagged; the controller accepts only which are *excluded*. Computing the
complement needs the site's whole network inventory, an object this resource
does not own and has to fetch separately.

`BeforeDelete` decides whether destroying the *resource* destroys the
*object*. `unifi_device` is the case: a device is physical hardware, so
"delete" can only mean "un-adopt," and that has to be opt-in
(`forget_on_destroy`), never automatic.

`Rehome` finds an object Network 11 stored under a new id, by a key that
survived the change (a device's MAC).

## Import routing

Every kit-served resource shares one `ImportState` implementation, because
every one is scoped by site and identified by an opaque controller ID. It
accepts three forms:

- **`"site:id"` or `"id"`**: the baseline. A prefix before the colon sets
  `site`; the rest is checked against `^[0-9a-f]{24}$` to decide whether it
  looks like a controller ID at all.
- **Import by name**: a surface that supplies both `Spec.Name` and
  `Backend.ReadByName` accepts a human handle instead of an ID. An explicit
  `"name="` prefix, or any handle that does not match the ID shape, is routed
  onto the name attribute and resolved on the resource's first read.
  `unifi_network`'s `name=Test VLAN` and `unifi_wlan`'s bare SSID both work
  this way. Without both members set, every handle routes to `id` exactly as
  before. The two exist as a pair because routing without a resolver strands
  the handle on an attribute nothing reads.
- **Import blocks with an identity** (Terraform 1.12+, `import { identity =
  {...} }`): core hands the handle through `req.Identity` instead of
  `req.ID`. Every managed surface but one declares a one-attribute identity
  schema (`id`, `RequiredForImport`), and `ImportState` reads it as a
  fallback when `req.ID` is empty. `unifi_setting` does not implement
  `resource.ResourceWithIdentity` at all, so it imports by `site:id`/`id`
  only. The identity is also *set* on the import response itself, not only
  in the following `Read`. Leaving it null there produces a confusing
  "Missing Resource Identity After Read" instead of a clean not-found when
  the imported handle names nothing.

## List resources

31 of the provider's 34 managed resources also serve a list resource
(`list.ListResource`), and every one of them configures it through
`ListSpec[S]` in `list.go`. No hand-written list resource remains, just as no
hand-written `resource.Resource` does. The three that serve none are
`unifi_account`, a deprecated alias over `radius_user`'s kit resource, and
`unifi_bgp` and `unifi_setting`, whose objects are site-singular and so have
nothing to enumerate. Every list surface declares the same shape (an optional
site and a repeated `filter { name = ...; value = ... }` block), so
`ListConfig`/`ListFilter` are shared types instead of generated per surface.
A descriptor supplies `ConfigSchema` (the generated list schema, one function
per surface, passed instead of derived because the kit cannot name a
per-package function generically), `DisplayName` (which field identifies one
result to a human), and `Filters` (a name → string-rendering function per
filterable attribute, rendered as strings on both sides because a `filter`
block's `value` is always a string on the wire regardless of the underlying
attribute's type).

## The generated-schema relationship

The schema, the Go model type and the descriptor's mechanical entries all
come from generators, and the goal is for everything to, with nothing decided
by hand. What is still hand-authored, in policy files and hand descriptor
entries, is debt being removed; [where-facts-come-from.md](where-facts-come-from.md)
states the rule, where each fact comes from, and what remains. The pipeline,
per surface:

1. **`cmd/sdk-bootstrap`** generates a *bootstrap*: which fields a resource's
   go-unifi SDK struct carries and the shape of each, read directly from the
   type checker against the go-unifi version `go.mod` resolves (the bootstrap
   records that module, version and commit) instead of transcribed by hand.
   This closes off a whole class of drift: a bootstrap can no longer describe
   a field as something it is not, because it is generated from the struct's
   own declaration.
2. **`provider-codegen/policy/<surface>.json`** holds what the compiler
   cannot yet generate from go-unifi's artifacts: how a Terraform attribute
   maps onto wire fields where that is not 1:1, which fields are omitted, and
   schema behaviour (validators, plan modifiers, defaults, custom types) not
   yet backed by a published fact. Each of these is meant to become a
   generated fact; see [where-facts-come-from.md](where-facts-come-from.md).
   Don't restate a fact the compiler already generates (required-on-create,
   `Sensitive`, constraint validators, empty-write guards); a hand-set
   `Sensitive` is refused outright.
3. **`cmd/provider-spec-compiler`** merges each surface's bootstrap and policy,
   writes its mapping report, and emits its schema function as Go under
   `internal/generated/<kind>_<surface>/`. One run compiles every surface. It
   refuses a bootstrap/policy pair whose digests disagree, unless the policy's
   digest is well-formed and merely stale; then it re-pins the policy file and
   continues, and the diff is the review signal. An attribute key the emitter
   cannot render is an error. A nested object is always a plain `types.Object`;
   `ObjectField`'s doc comment explains why.
4. **`cmd/metadata-contract-gen`** freezes the practitioner-visible type name
   for each generated surface.
5. **`cmd/descriptor-emitter`** writes the mechanical half of the descriptor
   itself into `<surface>_descriptor_gen.go`: the Terraform model struct, the
   nested element models and their attr-type maps, and every `Field` entry the
   artifacts already determine. That covers wire name and field kind from the
   mapping, SDK identifier and pointer-ness from the SDK structs through
   `internal/sdkshape`, `Elide` from `resourcekit.DerivedElide` over the
   generated schema, and `OmitZero` from the SDK's constraint table. It
   invents nothing. It skips a wire the artifacts cannot fully determine,
   leaving it for the hand descriptor to supply, and it skips anything the
   hand file has already claimed: a `Wire` it names, a `MappedElsewhere`
   entry, a nested model it declares its own
   `AttributeTypes()` for. The hand descriptor lays its remaining entries over
   the generated list with `resourcekit.Override`; each one is a place where
   the artifacts do not yet determine the mapping.

A descriptor then binds one generated schema function and one generated model
struct into a `Spec` (see `dns_record_descriptor.go` for the shortest
complete example). The framework reflects on the model's `tfsdk` tags to move
data in and out, and `Resource.Schema` serves the schema function.

### Why the pipeline is ours

The compiler replaces what a generic schema generator and its input format
would do. Nobody should later "simplify" that back into consuming someone
else's spec, for the reasons below.

This provider's correctness model is keyed on wire names and is
pointer-aware. A patch names wire keys, not attribute names. The
conformance censuses compare a descriptor's declared `Wire` against the SDK
struct's own JSON tag. The SDK's behaviour artifact and its `FieldConstraints`
table are both keyed by wire name too. And `*int64` versus `int64` is the fact
that decides `OmitZero`: whether a field that is legitimately zero goes out
as a zero or stays off the wire entirely.

HashiCorp's provider-code-spec format carries neither. It has a `name` (the Terraform
attribute name), no slot for a wire name distinct from it, and nothing
anywhere that records pointer-ness. The format is built to describe a
*Terraform schema*, and it describes one well, but it cannot describe a
*controller wire contract*, which is what this provider has to get right.

So `cmd/sdk-bootstrap` walks the SDK structs with `go/types` and records, per
field, its wire name, its Go name, its type and whether it is a pointer.
`unifi.Network` alone comes back as 275 fields, 174 of them pointers. Every
downstream instrument keys off that record.

The missing piece was a wire-contract artifact, not a schema spec. That now
exists on the SDK side, as `schemas/behavior.json` and the generated
`FieldConstraints` tables, and the compiler reads both. The SDK also ships a
`specification.json`, which is being retired and which nothing here has ever
consumed.

One naming wart: a bootstrap's `source.specification_sha256` does not digest
any specification file. It digests the SDK struct source bytes the bootstrap
was generated from, and the policy's matching `source_specification_sha256`
pins that same digest. The name predates the struct walk; `source_sha256`
would say what it means.

`go generate ./...` re-runs this whole pipeline and is expected to reproduce
`internal/generated/*` exactly. CI's `generate` job runs it and fails the
build on any diff, so the committed generated code can never silently drift
from what the generator would produce today.

## The validation story

Several independent checks, at different layers, hold this architecture
honest:

- **Conformance instruments** (`internal/resourcekit/*_check.go`) ask
  structural questions of a `Spec` that nothing else checks. `WireNameProblems`
  compares every field's declared `Wire` name against the SDK struct's own
  JSON tag by reflection. The wire name is hand-transcribed, and a typo there
  still compiles. `PatchProblems` does the same for the patch member a field
  writes.
  `ElideProblems` compares a field's `Elide` claim against the
  computed/optional/required disposition the generated schema gives the
  attribute. `ZeroReadProblems` runs every field's `ToModel` against a fully
  zeroed SDK object (the one input every surface must tolerate, since the
  controller omits whatever is unset) and reports what panics or produces a
  value its own type rejects. `NestedProblems` (see `ObjectField`, above)
  checks the nested-object hazard. Each check ships with its
  own positive control: a test that runs the check against a deliberately
  broken probe and confirms it fires, because a check that never fails looks
  the same as one that was never wired in. Every descriptor's tests in
  `unifi/` invoke these against its own `Spec`.
- **The golden schema snapshot** (`unifi/schema_snapshot_test.go`,
  `unifi/testdata/schema-snapshot.json`) serves every resource, data source,
  list resource, and action in-process and diffs the result against a
  committed snapshot. The diff covers `Default`s, plan modifiers, validators
  and custom types, none of which the wire protocol itself can express, so
  older baseline-style comparisons could not see them either. A schema change
  fails until the snapshot is regenerated
  (`UPDATE_SCHEMA_SNAPSHOT=1 go test ./unifi/ -run TestProviderSchemaSnapshot`)
  and the diff to that file is reviewed and committed alongside it. An
  intended schema change shows up as a visible diff and an unintended one as
  a failing test.
- **Write paths** (`unifi/write_paths_test.go`) asserts that every kit surface
  has a `Patch` and that every field writes the patch member it names.
- **Recorded requests** (`unifi/testdata/wire`) hold the exact requests each
  surface sends for a create, for each kind of change and for a removal. A
  test replays the steps and fails on any difference.
- **The acceptance suite** (`internal/livetest`, and every
  `_test.go` behind the `acceptance` build tag) runs the real provider against
  a pinned, emulated UniFi controller. It is the only layer that can observe
  what the controller actually does with a given write, and so the only one
  that shows which of the guarantees above hold only on paper until something
  round-trips through a live API. See [new-controller.md](new-controller.md)
  for how to run it and what pinning the emulator image buys.

Together, these check a descriptor's internal consistency (does it agree with
the SDK, the schema, and itself) without a controller at all, and only the
surface's actual *behavior* against the API needs the acceptance suite. That
is also why the unit and conformance suites run on every change while the
acceptance suite is reserved for a real controller boot.

## Extending the kit

Adding a **surface**: follow [new-controller.md](new-controller.md)'s
generation steps to get a schema and model, then write a descriptor
(`<surface>_descriptor.go` in `unifi/`) using the shortest existing one
(`dns_record_descriptor.go`) as a template, and let the conformance
instruments in "The validation story" tell you what you got wrong before an
acceptance test would.

Adding a **field kind**: only after checking whether an existing kind already
covers the shape (`internal/resourcekit`'s own comments call this out
explicitly). A new kind should live beside the others in
`internal/resourcekit`, implement the five `Field` methods, and be taught to
`ElideProblems`, `ZeroReadProblems`, and `WireNameProblems` if its zero-value
or wire-name semantics differ from what those checks assume by default.
`StringLikePtrField`'s addition to `elideExempt` is the template for that.
