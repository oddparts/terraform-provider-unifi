package providercodegen

// Compiles every policy and writes the schema packages, surface table, and
// generated kit descriptors.
//go:generate go run ../cmd/provider-spec-compiler -policy-dir policy -grouping-mappings-for setting -schema-dir ../internal/generated -surface-file ../surface/resources_gen.go -descriptors ../unifi
