# Adding support for a new controller release

This is the playbook for moving the provider onto a new UniFi Network
controller release. It covers what has to change, in what order, and how to
tell the result is correct before it ships. The work spans three repositories:
[go-unifi](https://github.com/ubiquiti-community/go-unifi) (the Go SDK this
provider is built on), this provider, and the emulated controller image the
acceptance suite runs against. It answers the question "can someone outside
this project reproduce a controller bump." Read
[architecture.md](architecture.md) first if you have not; this document
assumes you know what a descriptor, a bootstrap and a policy file are.

## 1. go-unifi: regenerate the SDK

The provider never talks to a controller's HTTP API directly. Every field it
reads or writes goes through a generated Go struct in go-unifi. A new
controller release changes the input to that generation, so the first step
happens in go-unifi: regenerate the SDK structs from the new release's field
definitions, and tag it.

This provider's `go.mod` tracks a fork of go-unifi (see the root `README.md`
for why, and for the `go mod edit -replace` invocation that moves it). Nothing
downstream of this step can start until a tag exists to depend on.

## 2. Provider: regenerate the schema

With the new go-unifi tag available:

1. **Bump the dependency.**

   ```
   go mod edit -replace github.com/ubiquiti-community/go-unifi=github.com/oddparts/go-unifi@vX.Y.Z
   go mod tidy
   ```

2. **Regenerate bootstraps for every affected surface.** `cmd/sdk-bootstrap`
   generates each surface's `provider-codegen/bootstrap/*.json` from the SDK
   struct, invoked through the `go:generate` directives in
   `provider-codegen/generate.go`. Re-running generation (step 4) regenerates
   every bootstrap from the new SDK commit. A struct whose fields changed
   shape produces a different bootstrap, which signals that the surface
   needs attention in the steps below.

3. **Let go-unifi drive policy.** Nothing here is decided by hand. A
   new, renamed or removed SDK field changes the bootstrap, and everything the
   compiler generates (required-on-create, `Sensitive`, validators, empty-write
   guards) follows automatically at step 4. Edit
   `provider-codegen/policy/<surface>.json` only where a go-unifi change
   requires it and the compiler can't yet generate what follows from it,
   and name that go-unifi change in the commit. If the change needs a fact
   go-unifi does not publish, fix go-unifi first. See
   [where-facts-come-from.md](where-facts-come-from.md).

   Omitted fields are still listed by name in the policy's `omitted` list:

   ```json
   "omitted": ["new_field_name"]
   ```

   Reasons the generator takes from go-unifi's per-network-type data are
   replacing that list, so it records today's state, not a free choice.
   A field that takes an `attribute`, a `semantic_id`, or per-member
   decisions of its own still goes in `fields`.

4. **Regenerate.**

   ```
   go generate ./...
   ```

   This re-runs the whole pipeline described in
   [architecture.md](architecture.md#the-generated-schema-relationship)
   (bootstraps, then policy compilation) and writes the result under
   `internal/generated/`. Review the diff as you would any other
   generated-code change: a surface with no policy change should regenerate
   byte-identical.

   When the declaration of a surface's SDK struct changes (its fields, or
   the comments on them, where the SDK records enum facts), its policy's
   `source_specification_sha256` changes by one line.
   The compiler re-pins a stale digest itself and announces it on stderr, so
   the surfaces to look at in step 3 are exactly the re-pinned policy files
   in `git status`. The digest covers the struct's own declaration, not the
   file it lives in, so a method added beside the struct does not re-pin
   it. A digest that is not a SHA-256 at all is refused and left unchanged.

5. **Update descriptors.** A new attribute needs a new `Field` entry in the
   surface's `unifi/<surface>_descriptor.go`, or a hook for a value the
   schema alone can't express (see
   [architecture.md](architecture.md#the-three-hooks)). A field that changed
   shape (renamed on the wire, became a pointer, changed unit) needs its
   existing entry updated. Run the conformance instruments for that surface
   (`go test ./unifi -run <Surface>`) before writing any acceptance test.
   They catch a wrong `Elide`, a wrong wire name, or an unmodelled
   force-emitted nested member without a controller.

6. **Update the golden schema snapshot.**

   ```
   UPDATE_SCHEMA_SNAPSHOT=1 go test ./unifi/ -run TestProviderSchemaSnapshot
   ```

   Review the diff to `unifi/testdata/schema-snapshot.json` as you would a
   schema change to any released provider: it records what changed, and
   future runs diff against it. Commit it with the descriptor and policy
   changes that caused it.

## 3. Validate

The unit and conformance suites need no controller:

```
go build ./...
go test ./unifi ./internal/resourcekit
```

A controller bump also needs a new controller image. The acceptance suite runs
against a pinned, emulated controller instead of a live one. The harness takes
the image tag from the SDK (`internal/controllertest.DefaultControllerImage`,
`ghcr.io/oddparts/unifi-network:<unifi.FloorVersion>-sim`), pinned by
the digest in `controllerImageDigests`. A floor release with no digest
fails the run, and `UNIFI_TEST_CONTROLLER_IMAGE` overrides it. CI
separately pins the version of `unifi-emu-herder`, which drives the
simulated devices the controller adopts. Both must move with a controller bump: build and publish
an image for the new release, then, if the new release needs device
behavior the emulator doesn't yet simulate, update the herder pin in
`.github/workflows/acctest.yaml`.

Each acceptance run boots its own controller and takes a few minutes:

```
export DOCKER_HOST=unix://$HOME/.colima/default/docker.sock \
  TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=/var/run/docker.sock \
  UNIFI_TEST_HERDER_BIN=/path/to/unifi-emu-herder \
  TF_ACC=1
go test -tags acceptance ./unifi -count 1 -timeout 900s
```

`-tags acceptance` is mandatory. The harness that starts a controller sits
behind that build tag on purpose (see
`unifi/provider_acceptance_harness_test.go`), so a plain `go test ./unifi`
never pulls in a container runtime. Without the tag, `TF_ACC=1 go test ./unifi`
refuses to run instead of silently skipping every acceptance test
(`unifi/provider_acceptance_stub_test.go`). To validate against a controller
you started yourself (real hardware, or a manually run instance of the new
image) instead of the harness's own docker-compose lifecycle, set
`UNIFI_SKIP_CONTAINER=1` alongside `UNIFI_USERNAME`, `UNIFI_PASSWORD`, and
`UNIFI_API` pointing at it (`unifi/provider_test.go`).

## Gate before shipping a controller bump

1. `go build ./...`
2. `go test ./unifi ./internal/resourcekit`, with every conformance
   instrument and unit test green.
3. `go generate ./...` produces no diff against the committed tree (this is
   what CI's `generate` job checks on every change; a controller bump is the
   change most likely to fail it).
4. The full acceptance suite, green against the newly pinned controller
   image.
5. `unifi/testdata/schema-snapshot.json` updated and reviewed if the served
   schema changed at all, committed in the same change as the descriptor
   updates that caused it.

Every step above runs from this repository, the go-unifi tag it depends on,
and a publicly published emulated-controller image, and needs nothing else.
That answers "can the next controller release be supported from what is
published here".
