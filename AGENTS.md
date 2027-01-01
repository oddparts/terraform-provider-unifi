# Notes for coding agents

The rules for changing this provider are in
[Where the schema comes from](docs/development/where-facts-come-from.md):
resources and attributes are generated from what go-unifi publishes, never
written by hand, and what is still hand-written is debt to remove.
[docs/development/architecture.md](docs/development/architecture.md) covers the
pipeline and the resource engine, and
[docs/development/new-controller.md](docs/development/new-controller.md) covers
moving to a new controller release. [CONTRIBUTING.md](CONTRIBUTING.md) and the
README's Contributing section cover building, testing and commits. Read them
before changing anything under `provider-codegen/`,
`internal/providercompiler/`, `internal/generated/` or a
`unifi/*_descriptor*.go` file.

What those docs don't say:

- After any policy, generator or go-unifi change, run this loop and inspect
  the generated diff. That diff is the change users will see.

  ```
  go generate ./...        # until a second run changes nothing
  go test ./...            # the whole module, not just the package you touched
  go vet ./... && go vet -tags acceptance ./...
  golangci-lint run ./... && golangci-lint run --build-tags acceptance ./...
  ```

- Run acceptance tests (`-tags acceptance`, `TF_ACC=1`) only through CI.
  Never run them on a local machine.
- Keep one live run in flight at a time.
- Never print a secret, a credential, or a write body that carries one.
