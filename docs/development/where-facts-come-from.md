# Where the provider's schema comes from

The provider's schema and wire mapping come from the controller, not from
people. A Terraform attribute exists because the pinned UniFi Network
release defines the field it maps to. Everything the provider says about that
field comes from the same place: its type, whether it is required, what
values it accepts, whether it is secret, and what the controller does when a
write sets it, empties it or leaves it out. Nothing new is decided by hand.
What is still hand-written is listed below as debt to remove, not a layer to
extend.

## What go-unifi publishes

Every fact comes through go-unifi, the SDK pinned in `go.mod`. go-unifi takes
field definitions from the controller build's own files, measures the
controller's behaviour against real builds, and publishes both. go-unifi's
documentation explains where those facts come from; this document covers how
the provider reads them. The provider reads only what go-unifi publishes,
through the Go package `oddparts.dev/go-unifi/meta`, which the compiler
imports.

| Fact | Published by go-unifi as | In `meta`, and its use |
| --- | --- | --- |
| Which fields an object has, their wire names, Go types and pointer-ness | the SDK structs | `Resources`, one `FieldMeta` per field; a policy names its structs in `sdk_structs` |
| Accepted values (enums, patterns, ranges) | the controller's field definitions | `Constraint`; the compiler turns them into validators |
| Which fields are secrets | `unifi.SensitiveFieldsByCollection`, go-unifi's secret list, keyed by the collection the wire contract names for each type (v2 types included) | `Sensitive`; the attribute is marked `Sensitive` |
| Which fields are a stored object's envelope (`_id`, `site_id`, the `attr_*` flags) | the generator's envelope fields | `Envelope`; an omitted envelope field is reported as `envelope` |
| What the controller does with a write: required on create, minimum list sizes, measured integer ranges, what `""` and a left-out field do, per discriminator (for example NAT type) where that varies | `schemas/behavior.json` and `behavior.floor.json`, one per served release | `Measured`, one entry per release or set of releases that agree |
| Which other stored values a write also changes: `mirrors` for a value two fields share both ways, `side_effects` for a one-way change, each a comma-joined list of `<Go type>.<wire field>` or `none` | `writes.<type>.mirrors` and `writes.<type>.side_effects` in `schemas/behavior.json`, per served release | `Measured.Mirrors` and `Measured.SideEffects` |
| What the controller did with a write of a field: an outcome starting `stored`, `refused ` or `accepted, not stored as sent` | `writes.<type>.stored_when_written` in `schemas/behavior.json`, per served release | `Measured.Written`, read for settings sections only |
| When the controller's own web UI sends a field, as a set of wire values (`vpn_type=wireguard-client`) | each release's UI bundle | `Measured.UISends` |

go-unifi already publishes more than the provider builds the schema from:
the rest of the `meta` package, and further behaviour (coercions) in
`schemas/behavior.json`. Those are the next things to generate from, not facts
to copy by hand. Which fields exist on which release, fields
owned by a preference setting, fields the controller discards and the
per-branch applicability of an object's fields are read today only to explain
omitted fields, as described below.

When two served releases disagree, the schema takes the stricter answer, so
one configuration works against both. If go-unifi doesn't publish a fact,
don't fill it in here by hand: measure it in go-unifi, publish it, then use it.

## What the generator already handles

- Required-on-create, from measured create refusals. A field the provider
  fills itself on create stays optional to the user.
- Minimum list sizes, from measured refusals.
- Integer ranges, from go-unifi's measured ranges, as a `Between` validator
  on a number attribute. The range is what every release serving the type
  accepts; a field some serving release publishes no range for gets none. A
  range on a string attribute (a port that may hold `80,443` or
  `8000-8010`) is not turned into a validator, and the compiler prints a
  notice for it on every `go generate`.
- `Sensitive`, from go-unifi's secret list. A hand-set flag on such a
  field is refused as duplication.
- Validators, from the SDK's constraint tables: a fixed value set, a numeric
  range, a length bound, or a pattern.
- Empty-value guards, from measured behaviour: where the controller refuses
  `""` but clears a field that is left out, the provider leaves it out, per
  discriminator (for example NAT type) where that varies.
- Defaults apply only when a resource is created and never rewrite an
  imported or stored value. The default values themselves are still written
  in policy, as listed below.
- Settability, for a field the policy marks `"settability": "derived"`. The
  attribute is Optional+Computed only where every release serving the type
  publishes evidence that the controller takes a written value: a measured
  accepted spelling that reads back as a value, a value verdict, `absent_when_unset`, a measured range,
  or a create refused without the field. Otherwise it is Computed-only, its
  description says so, and the mapping report lists it under
  `computed_only` with the reason `settability unmeasured`. A field
  go-unifi's `ReadOnly` lists on any serving release (measured, or
  declared read-only by the controller's own classes) is Computed-only
  whatever other evidence says, and is reported as `read_only`, naming the
  releases when not all of them list it. A hand-written Optional or
  Required on such a field is refused. The policy sets no disposition,
  plan modifier or default for a derived field.
  A member of a `unifi_setting` section (a grouping member naming its
  settings struct in `structural_source`) can be derived too, and is
  decided against that struct's facts. There the compiler also reads
  `stored_when_written`, matching only the outcome's prefix: a write
  `refused` on any serving release makes the member Computed-only, its
  description quotes the controller's verdict (`400
  api.err.Invalid`), and the mapping report lists it under
  `computed_only` with the reason `refused_when_written` and the verdict
  as `detail`, naming the releases when not all of them refused. That is
  how `global_network.default_security_posture` became read-only: both
  served releases refuse even a write of the value they hold. `stored`
  and `accepted, not stored as sent` add no constraint. A section member
  the policy declares settable by hand is refused at generation once
  go-unifi records its write refused. Only sections read the outcome:
  go-unifi measures a section by writing back the value it holds, while
  for other types it writes a placeholder (`"probe"`) whose refusal says
  nothing about a real value.
- Every fact about a struct is looked up under one name: the wire
  contract's `schema_resource` (`settings.Usg` is `SettingUsg`), or the
  Go type name for a top-level `unifi` type that has none. Generation
  stops, naming the struct, when that name is missing from `sdk_types`
  (described below), or when the artifact files facts for the struct
  under its Go type name instead. Either way the facts would go unread
  and every derived rule would quietly fall back to unmeasured. A struct
  with no facts under either name compiles as unmeasured.
- One writer per stored value. Some controller values can be written
  through two objects: writing the global network configuration's
  `mdns_enabled_for` also rewrites the LAN network's `mdns_enabled`. If
  two resources could both set such a value, each apply would undo the
  other's. When a derived field would be settable, but go-unifi's
  `mirrors` or `side_effects` for it name a field that another resource
  already serves as settable, the field is served Computed-only instead.
  Its description names the attribute that manages the value, and the
  mapping report lists it under `computed_only` with the reason
  `one_writer`, the values it would change (`targets`) and the
  attributes that write them (`managed_by`). Targets are the union over
  every release that serves the type. A field whose facts say `none`, or
  name only values no other resource sets, follows the evidence as usual.
  A field the policy declares settable by hand is refused instead, since
  the compiler can't override a hand decision; mark it
  `"settability": "derived"`.
  A target is matched to a surface by its type's name, as go-unifi's wire
  contract gives it (`schema_resource`, so `settings.Mdns` is `SettingMdns`).
  A fact naming a type `meta` does not describe is refused at generation,
  naming the fact, since it could match no surface and would let a second
  writer through. A target of a known type whose field go-unifi's definitions
  don't carry (`SettingMdns.enabled_for`: the controller's mDNS document has
  it, `settings.Mdns` does not) has no writer to find. It doesn't hold the
  field, and the mapping report lists it under `unmodelled_targets` with the
  reason `not modelled: no incumbent`. Each surface compiles on its own, so
  each mapping report lists, under `shared_writes`, its settable attributes
  whose value some published fact names, and every compile reads the other
  surfaces' committed reports. When a new fact changes which surface writes a
  value, the first `go generate` run can compile a surface before the writer's
  report is updated; the second run settles it, which is why the loop in
  `AGENTS.md` runs until nothing changes.
  `TestGlobalConfigNetworkHasOneWriterPerValue` checks the outcome for the
  global network configuration from the committed reports, and keeps every
  attribute of that resource Computed-only until go-unifi publishes
  `side_effects` for it on every served release.

## What a policy leaves out

The compiler fills these in, so a policy names them only where a surface
differs. `internal/providercompiler/policy_defaults.go` has the rules.

- `timeouts` on every surface. `id` and `site`, given only their text as
  `id_description` and `site_description`.
- `terraform_name` where it equals the wire name, `disposition` where it is
  `managed`, `generator_name`, and a collection's `element_type`.
- `computed_optional_required` where it is `computed` on a data source. A
  field of a managed resource that leaves it out has its settability derived.
- A field of the object's envelope, a field no served release stores, and
  every field of an action, which writes none. They are still reported as
  omitted, with the reason. Any other new field stops the compiler until the
  policy places it.
- The imports of a Go expression in `plan_modifiers`, `validators` or a
  `custom` default, written as a plain string. A `custom_type` is written as
  its value type's name, such as `"timetypes.GoDuration"`.

## What is still written by hand

Counted on main at the time of writing. Each item is debt to remove.

- Omitted fields. The policy files list 4,264 fields the provider does not
  expose. 1,998 of them belong to list resources, which omit their whole
  lead struct by design: a list resource's schema is list configuration,
  not the object, so those entries carry no per-field reason and list
  resources write no mapping report. For every other surface the list of
  what is omitted is still a hand decision, but why each field is omitted
  is not typed anywhere. The compiler derives a reason for each of those
  2,403 omitted fields (the policy lists plus members omitted inside
  groupings and objects) from what go-unifi publishes and writes it to the
  surface's mapping report (`omitted` and the `omitted_reasons` counts): a
  field of the object's envelope (promoted from an embedded struct, or
  marked envelope by go-unifi's wire contract), absent on a served
  release, discarded by the controller, owned by a preference setting,
  read-only, or,
  for an object measured per branch (each network purpose), stored on no
  branch, refused on every branch, stored only on some branches, or filled
  in by the controller. A reason holds on every release that serves the
  type, or names the releases it holds on. A field no published fact
  explains is reported as `unmeasured`: that is the remaining gap, 1,619
  of the 2,403 at the time of writing.
  On the surfaces that project the polymorphic `Network` type (network,
  wan, vpn_client, vpn_server, site_to_site_vpn) the same gap is reported
  as `belongs: unmeasured`: go-unifi's data cannot show whether the field
  belongs to that kind of network at all. A policy may name the branch its
  surface writes (`"branch": {"purpose": "vpn-client", "vpn_type":
  "wireguard-client"}`, checked against go-unifi's measured branches by
  the compiler). The descriptor emitter generates the surface's
  discriminator wires and the values a create starts from out of the same
  branch, and `TestPolicyBranchMatchesTheDescriptor` checks the hand
  `New` still applies them. On such a surface a field the controller's UI
  sends on one of the surface's branches, on any served release, is
  reported as `belongs: ui_sends_when` instead, with the matching UI
  conditions, and every compile prints a notice for it: the field belongs
  and the provider does not serve it yet. The fact is positive only, so a
  field the UI does not list stays `belongs: unmeasured`. Belonging does
  not make a field settable; served, it takes `"settability": "derived"`
  like any other field. Only vpn_client names its branch so far.
- Invented attributes (64). No wire field carries these, for example a
  file-upload alternative to a set of fields. Each one's policy entry states
  why it exists.
- Schema behaviour: 80 validator blocks, 331 plan-modifier blocks and 187
  default values in policy, none of them backed by a published fact yet.
- Claims (27). Each spreads one Terraform attribute over several wire
  fields, through its own pair of mapping functions.
- Descriptions (1,660). Attribute documentation text.
- Descriptor entries. 62 hand descriptor files lay entries over the
  generated ones; 16 carry a custom field or a `Prefetch` hook.

## Rules

- Never add a field, default, validator, enum value or behaviour rule because
  you saw a controller do something. Get the fact into go-unifi and
  generate from it.
- Never probe a controller by hand to settle a schema question. Facts come
  from go-unifi's captures and measurements, or from the provider's own
  acceptance tests running through the provider.
- A policy change must follow from a go-unifi change you can name. If you
  can't name it, the policy change doesn't belong.
- Guard tests enforce parts of this: the schema-fact coverage tests in
  `unifi/`, the compiler's own tests, and checks such as
  `TestNoSchemaPlansANullStateAsNull`. When you remove a hand-written piece,
  extend them so it can't come back.

go-unifi documents how it captures and measures these facts.
[architecture.md](architecture.md) covers the generation pipeline and the
resource engine the generated code plugs into.
