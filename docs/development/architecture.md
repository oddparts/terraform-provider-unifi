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
that map `M`'s attributes onto `S`'s, plus whatever hooks and backend closures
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

- **`Backend[S]`** is the SDK client, reached through closures instead of an
  interface the SDK would have to satisfy. `Create`, `Read`, `Update`,
  `Delete`, `List`, `GetID`, `SetID` are functions bound to real methods on
  `*unifi.ApiClient`: `client.CreateDNSRecord`, `client.GetDNSRecord`, and so
  on. The method names are the one part of a resource the mapping artifact
  does not carry. `UpdateDNSRecordFields` is a different method from
  `UpdateDNSRecord`, and choosing between them decides what the provider may
  overwrite; no generator can infer that from a naming convention. Binding it
  as a closure means a wrong or renamed method fails at compile time, in the
  file that got it wrong, instead of at a runtime call the type system could
  not check.

- **`Spec[M, S]`** is everything about one resource that varies: its type
  name, its `Field` list, its hooks, and the accessors for the three
  attributes every managed surface carries but no policy declares as a field
  (`ID`, `Site`, `Timeouts`). These are closures for the same reason
  `Backend`'s methods are: an interface with setters needs pointer receivers,
  which would force a second type parameter through every generic signature
  in the package. A closure costs three lines per resource and is checked the
  same way the fields are.

Create has two shapes, and exactly one applies per surface. `Backend.Create`
POSTs a whole new object. That is correct wherever the controller holds
nothing yet, so an attribute the plan left unset takes a controller default
instead of overwriting a live value. `Backend.CreateFields` is a masked PATCH,
built the same way as an update, for a surface whose object the controller
already holds. Two surfaces take the second shape. `unifi_device` always does,
because the provider *adopts* a device instead of creating it: the hardware
exists, fully configured, before Terraform ever names it. `unifi_wan` does
because its create can turn into an adoption mid-flight. The POST goes out
first, and on a `WanConfigurationForNetworkGroupAlreadyExists` conflict it
overlays the existing WAN, where only a mask keeps the plan's unset fields
from zeroing an interface's live config. Exactly one of the two may be set. If
a descriptor supplies both or neither, the kit refuses at build time with a
panic-safe error (not a compile error, since the choice is per-instance), and
`TestEveryKitWritePathIsClassified` pins the two patching creates by name.

Update has only one shape. `Backend.UpdateFields` is a field-masked write (the
model this provider is built around; see below), and every kit descriptor sets
it. The kit once had a whole-object alternative, `Backend.Update`, which
fetched the object fresh and applied only the masked fields onto *that*,
getting the safety of a field-masked write through fetch-then-patch instead of
through the wire encoding. No registered surface ever set it, so it was
removed. The surfaces that once wrote whole objects by hand (BGP, dynamic DNS,
power supervisor, site, WireGuard peer, WAN and every `unifi_setting` section)
all set `UpdateFields` now, and `Update<T>Fields` exists on the pinned SDK for
every one of their types. One `UpdateFields` closure still ends in a
whole-object PUT, because the mask cannot express what it needs:
`setting_usg`'s `ip_filtering` lives *inside* the `usg_geo` document, and a
mask names top-level keys only. So the closure fetches `usg_geo`, applies the
masked fields onto that document's `IPFiltering`, and sends the parent back.
That is fetch-then-patch, the safety the removed `Backend.Update` offered,
kept in the one place it is the only option.

## Field: the mapping unit

Every attribute a descriptor maps implements `Field[M, S]`:

```go
type Field[M any, S any] interface {
    WireName() string
    ToSDK(ctx context.Context, model *M, sdk *S) diag.Diagnostics
    ToModel(ctx context.Context, sdk *S, model *M) diag.Diagnostics
    SetInPlan(plan *M) bool
    CopyPlanToState(plan, state *M)
}
```

`SetInPlan` is the interface's load-bearing method, because a create and an
update share one concept: *presence*. A create sends every field the plan set
(everything else takes a controller default); an update sends only the fields
the plan set, named explicitly in a mask (everything else keeps the
controller's current value). One predicate answers both questions, so a field
kind that gets presence right is right on both write paths at once, and one
that gets it wrong is wrong on both.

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
`object_field.go`, and `scattered_object_field.go`.

**Scalars**: `StringField`, `BoolField`, `Int64Field` map a plain Terraform
scalar to a plain Go scalar. `BoolField` has no `Elide` on purpose: a `false`
read back from the controller is a value, not an absence, so nulling it on
zero would fight a configuration that legitimately set it. `StringField` and
`BoolField` accept a `WriteWhen` predicate that suppresses both the write and
the field's presence in the update mask. A field can be silenced entirely
under some other attribute's condition, and because the predicate gates the
mask as well as the write, a suppressed field can never be named on the wire
carrying a stale value. `Int64Field` has neither: it is `Wire`, `Model`, `SDK`
and `Elide`, and an integer wire that needs a condition takes
`Int64PtrField`'s three states or a hook instead. `StringField` also carries
`ReadDefault`, the value the model takes when the controller reports the
attribute empty. It sits on the field instead of in a hook because `List`
builds its models from `ToModel` without running any hook, and a hook-based
default would read one way through the resource and another through the list.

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
read from the API, never sent, and never named in an update mask. It is a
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
explicitly named as `Unmodelled`. A field mask names top-level keys only (it
cannot say "send `source.zone_id` but not `source.match_mac`"), so masking the
parent sends every member the model does not carry as that member's Go zero,
on every apply.

**Nested objects with no SDK struct**: `ScatteredObjectField` is for a model
object whose members are several unrelated flat fields on the SDK type, with
no struct grouping them (`vpn_client`'s `wireguard` spans ten sibling fields
on `Network`, related only by the Terraform schema). Its `Wires []string`
names every SDK field it spans, and *all* of them join the update mask when
the object is set; naming a subset would write a subset while the apply
reports success. Two further fields refine that. `ConditionalWires` names a
wire `Encode` writes only sometimes (with the predicate for when), so the mask
does not carry a wire go-unifi would then zero out. `ReadOnlyWires` names a
wire that is decoded but never encoded (a controller-issued key the API
rejects on write), so it stays out of the mask while still being declared and
checked against the SDK's JSON tags. Both have their own conformance checks
(`ConditionalWireProblems`, `MaskedZeroProblems`); see "The validation
story."

Write-only has no kind of its own. A generic `WriteOnlyStringField` for a
`terraform-plugin-framework@v1.19` `WriteOnly` schema attribute was built and
then removed, because no descriptor ever set it. Terraform nulls a write-only
attribute in every plan it persists to disk, on both the plan and apply RPCs,
so by the time `Create` or `Update` runs, the plan carries null for it
whatever the practitioner wrote. Only `req.Config`, re-evaluated fresh at
apply, still holds the value. The provider's three write-only attributes
(`wlan`'s `passphrase_wo`, `vpn_client`'s `wireguard.private_key_wo`, and
`site_to_site_vpn`'s `pre_shared_key_wo`) each read config directly in a
hand-written `BeforeSend` hook and stash the value onto the working model
before the rest of the write path runs, then null it back out of the model in
`AfterReceive` so it never survives into recorded state. A shared kind would
only have centralized the null-and-stash boilerplate. Each surface still makes
its own judgment about *what* to stash the value onto, so each of the three
keeps its own hook.

## The three hooks

Most surfaces need none of this: their wire form is a pure function of their
own attributes, expressible entirely as a `Field` list. Three surfaces are
not. Instead of letting each invent its own escape hatch, `Spec` declares
three hook points, all optional:

```go
Prefetch     func(ctx context.Context, site string) (any, diag.Diagnostics)
BeforeSend   func(ctx context.Context, config, effective *M, prior M, sdk *S, prefetched any) diag.Diagnostics
AfterReceive func(ctx context.Context, sdk *S, model *M, prior M, prefetched any) diag.Diagnostics
```

`port_profile` is why these exist. The practitioner declares which VLANs
*are* tagged; the controller accepts only which are *excluded*. Computing the
complement needs the site's whole network inventory, an object this resource
does not own and has to fetch separately. It is also a decision about meaning
instead of mapping, so a generator should never emit it. `Prefetch` runs
once, before the SDK object is built, and hands its result to the other two
hooks.

`BeforeSend` takes *two* models, `config` and `effective`, because they answer
different questions. `config` is what the practitioner literally wrote, for a
hook that must reject an illegal combination the practitioner actually typed
(e.g. rejecting `tagged_networkconf_ids` set together with
`excluded_networkconf_ids`). `effective` is the model the SDK object was just
built *from* (the plan on create, the state-with-plan-applied on update), for
a hook that *derives* a value and needs to see everything the object will
carry, not only what changed. `BeforeSend` also takes `prior`, the model as it
stood before this apply merged the plan onto it (the zero value on create,
since nothing held a value before), for a hook that must compare what changed
instead of seeing only the new plan. `vpn_server` and `vpn_client` use it to
find a DNS server the new list no longer covers and clear that slot on the
controller in the same write, instead of leaving a dropped server in place.

`AfterReceive` takes `prior`, the model as it stood before this read
overwrote it (the plan on create, the state on read, the state-with-plan on
update). Without it, an attribute no `Field` claims cannot be reconstructed on
refresh: `unifi_device`'s `port_override` is rebuilt from the *managed* port
set carried in `prior`, not from every port the switch reports. And an
attribute a `Field` *does* decode has already been overwritten in `model` by
the time `AfterReceive` runs, so `prior` is the only place a hook can still
see what was there before. The clearest case this closed is `vpn_client`'s
`wireguard` block, written from a config file the provider parses once.
Without `prior`, every later refresh forgot which mode the practitioner had
configured and produced an apply Terraform refuses outright instead of a
diff.

A fourth, narrower hook, `BeforeDelete`, decides whether destroying the
*resource* destroys the *object*. `unifi_device` is the case: a device is
physical hardware, so "delete" can only mean "un-adopt," and that has to be
opt-in (`forget_on_destroy`), never automatic. Without this hook every
`terraform destroy` targeting a device would forget real hardware whether the
configuration asked for it or not.

## The masked write model

The update path is built around one question: for this apply, exactly which
SDK fields may the provider touch?

`Spec.WireFields(plan)` answers it. It walks every `Field`, keeps the ones
`SetInPlan` reports true for, and collects each one's wire name(s): a
`ScatteredObjectField` contributes every wire it spans, every other kind
contributes one. `Spec.AlwaysWire` adds names unconditionally. `BeforeSend`
derives some attributes from a *different* attribute entirely (again,
`port_profile`), so nothing in the plan puts them in the mask on their own,
and without forcing them in, an update could silently write nothing for an
attribute the practitioner did change. The kit refuses an empty result
outright: a masked update naming no field is a no-op patch, and the kit
treats that as a descriptor defect instead of sending it.

`Spec.UnwritableWires` exists because one SDK type, `unifi.Network`, carries
all seven of the controller's network purposes across five surfaces (`wan`,
`vpn_client`, `vpn_server`, `site_to_site_vpn`, and plain networks), and
which of its 275 exported fields the encoder actually emits depends on which
purpose is set. A field a descriptor declares but the *current* object's
encoder will not emit is not a "send zero" case (what an omitted mask name
would normally mean): go-unifi hard-errors on a masked name it never emits at
all. This hook reports what to drop before the mask reaches the wire, and the
kit subtracts it, so a purpose-mismatched field never reaches the controller
as an error the practitioner cannot act on. `network`, `vpn_client` and
`port_profile` each declare one. `port_profile` does so for a different
reason: a slot the practitioner never configured stays off the wire instead
of going out as an empty string.

Every surface goes through this path. No hand-written resource builds and
sends whole objects outside it, and no hand-rolled mask sits beside the kit's
own; the masked write is the only update shape the provider has.

Plan wins over response, for anything the plan set. After a create or update
returns, `Spec.ApplyPlanToState` copies every `Field`-covered attribute the
plan set back over the response; the response fills in only the attributes
the plan left null or unknown. The kit does this because a controller's
response is often *silent*. A VLAN-only network's encoder omits most of that
surface's wire fields, so trusting the response wholesale would read back
null or false for values the practitioner explicitly configured, and
Terraform correctly refuses that as an inconsistent result.
`copyUncoveredPlanValues` extends the same rule to attributes *no* `Field`
claims at all. An attribute owned entirely by a hook (network's `vlan`,
derived by `BeforeSend` into two different wire fields) would otherwise never
have its plan value copied anywhere, because the generic `Fields` walk never
visits it.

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
3. **`cmd/provider-spec-compiler`** merges a surface's bootstrap and policy
   into a `provider-code-spec.json`, the format
   `terraform-plugin-codegen-framework`'s `tfplugingen-framework generate`
   consumes to emit Go under `internal/generated/<kind>_<surface>/`. That
   tool's own subcommands are only `all`, `provider`, `resources`, and
   `data-sources` (`tfplugingen-framework generate --help` shows the current
   set, checked against this worktree's pinned version). It has no `list` or
   `action` subcommand, even though the code-spec format it reads carries its
   own `listresources` and `actions` members. The compiler refuses a
   bootstrap/policy pair whose digests disagree, unless the policy's digest
   is well-formed and merely stale; then it re-pins the policy file and
   continues, and the diff is the review signal.
4. Two of this repo's own tools cover exactly that gap: `cmd/list-resource-gen`
   and `cmd/action-gen` read a code-spec's `listresources`/`actions` members
   and emit the Go the upstream generator has no subcommand for. A further
   handful patch flaws in what the upstream generator does emit.
   `cmd/nested-type-dedup` resolves a name collision the generator produces
   when two nested blocks share an attribute name. `cmd/nested-custom-type-strip`
   and `cmd/generated-value-strip` remove generated bindings and value-layer
   code nothing in the runtime calls (every nested object here is handled as
   a plain `types.Object`, never the generator's own `<X>Value` type;
   `ObjectField`'s doc comment explains why that door is closed).
   `cmd/metadata-contract-gen` freezes the practitioner-visible type name for
   each generated surface.
5. **`cmd/descriptor-emitter`** writes the mechanical half of the descriptor
   itself into `<surface>_descriptor_gen.go`: the Terraform model struct, the
   nested element models and their attr-type maps, and every `Field` entry the
   artifacts already determine. That covers wire name and field kind from the
   mapping, SDK identifier and pointer-ness from the SDK structs through
   `internal/sdkshape`, `Elide` from `resourcekit.DerivedElide` over the
   generated schema, and `OmitZero` from the SDK's constraint table. It
   invents nothing. It skips a wire the artifacts cannot fully determine,
   leaving it for the hand descriptor to supply, and it skips anything the
   hand file has already claimed: a `Wire` it names, an `AlwaysWire` or
   `MappedElsewhere` entry, a nested model it declares its own
   `AttributeTypes()` for. The hand descriptor lays its remaining entries over
   the generated list with `resourcekit.Override`; each one is a place where
   the artifacts do not yet determine the mapping.

A descriptor then binds one generated schema function and one generated model
struct into a `Spec` (see `dns_record_descriptor.go` for the shortest
complete example). The framework reflects on the model's `tfsdk` tags to move
data in and out, and `Resource.Schema` serves the schema function.

### Why the front half of the pipeline is ours

Step 3 hands off to the official generator on purpose: all 45 generated
surfaces (33 resources and 12 data sources) go through
`tfplugingen-framework`, consuming the `provider-code-spec.json` our compiler
produces. This repo replaced only the *front* half, the part that decides
what the spec says. Nobody should later "simplify" that back into consuming
someone else's spec, for the reasons below.

This provider's correctness model is keyed on wire names and is
pointer-aware. A masked write names wire keys, not attribute names. The
conformance censuses compare a descriptor's declared `Wire` against the SDK
struct's own JSON tag. The SDK's behaviour artifact and its `FieldConstraints`
table are both keyed by wire name too. And `*int64` versus `int64` is the fact
that decides `OmitZero`: whether a field that is legitimately zero goes out
as a zero or stays off the wire entirely.

The provider-code-spec format carries neither. It has a `name` (the Terraform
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
  still compiles and silently masks a field the controller does not have.
  `ElideProblems` compares a field's `Elide` claim against the
  computed/optional/required disposition the generated schema gives the
  attribute. `ZeroReadProblems` runs every field's `ToModel` against a fully
  zeroed SDK object (the one input every surface must tolerate, since the
  controller omits whatever is unset) and reports what panics or produces a
  value its own type rejects. `NestedProblems` (see `ObjectField`, above) and
  `MaskedZeroProblems`/`ConditionalWireProblems` (see `ScatteredObjectField`,
  above) check the two nested-object mask hazards. Each check ships with its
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
- **Write-path classification** (`unifi/write_paths_test.go`) reads every
  kit surface's `Backend`, asserts per surface that exactly one of
  `Create`/`CreateFields` is set, and records which, by name, against the set
  of kit-served surfaces. This makes "`unifi_device` and `unifi_wan` are the
  only creates that patch" a checked fact instead of a claim a reader has to
  take on faith; a third surface joining that list is a decision someone has
  to state. Update needs no such check: every kit surface's `Backend` has only
  `UpdateFields` to set.
- **The acceptance suite** (`internal/controllertest`, and every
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
