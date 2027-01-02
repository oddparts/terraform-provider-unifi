# Contributing

The provider is generated from what go-unifi publishes about the controller,
not written by hand. Read
[Where the schema comes from](docs/development/where-facts-come-from.md)
first.
[architecture.md](docs/development/architecture.md) explains how the provider
fits together, and [new-controller.md](docs/development/new-controller.md)
covers a new controller release.

## Build

```
go build ./...
```

## Generate

```
go generate ./...
```

Run it after changing a policy file, the pinned go-unifi commit or a generator
tool, and commit the result. CI fails a PR whose output doesn't match a
clean-tree run.

## Test

```
go test ./...
```

`go test ./unifi` includes a lifecycle test of every resource. A new resource
or attribute may need an example value in `unifi/lifecycle_examples_test.go`.

## Examples

```
make validate-examples
```

It builds the provider and validates every directory under `examples/`, so it
needs `tofu` and `terraform` on `PATH`. Terraform is used only for list
resources and actions, which OpenTofu does not support. An importable resource
also needs a `resource.tf` and an `import.sh` whose commands name a resource
that file declares.

## Acceptance tests

```
export TF_ACC=1 UNIFI_TEST_HERDER_BIN=/path/to/unifi-emu-herder
go test -tags acceptance ./unifi -count 1 -timeout 900s
```

For a non-default Docker socket, set `DOCKER_HOST`/`TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE`.
Use unifi-emu-herder 0.6.0 or later, which sets the socket override for its own
containers; CI pins the version in `.forgejo/workflows/acctest.yaml`.
The tests block traffic, rewrite WAN settings and forget devices, so they run only
against a controller the harness boots for them. There is no way to point them at
your own controller: `UNIFI_SKIP_CONTAINER` is refused.

`UNIFI_TEST_LANE=uos` runs the tests against a UniFi OS console, which starts as
an empty site. `UNIFI_TEST_UOS_FIXTURE=migrated` starts it from a site upgraded
from the standalone release with an adopted access point, switch and gateway,
and `UNIFI_TEST_UOS_FIXTURE=migrated-zbf` from the same site switched to the
zone-based firewall before the upgrade. The device tests need one of these two
fixtures. The migrated devices are offline, so device tests there check what
the controller stores, not what a device applies.

To change the SDK version, run `go get oddparts.dev/go-unifi@<version or commit>`
and `go mod tidy`.

## Lint

CI runs `golangci-lint`; run it locally before opening a pull request.

## Release

Merge the CHANGELOG entry, then run the `cut release` workflow from main with
the version and the full sha of a commit on main. It tags that commit only if
the newest result of each of these passed on it: `Build`, `GolangCI Lint`,
`forge-test`, `Validate examples` and a run of the Acceptance Tests workflow,
scheduled or dispatched. A dispatch whose `ref` input names something else, or
that set `run` or `controller`, does not count, and a run still in progress
counts as not passed. It lists whatever is missing.

The release workflow refuses any tag that was not cut this way, so do not tag
by hand. Tags never move: fix a bad release with the next patch release.
