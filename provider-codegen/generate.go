package providercodegen

// Compiles every policy and writes its mapping report and schema package.
//go:generate go run ../cmd/provider-spec-compiler -policy-dir policy -grouping-mappings-for setting -output-dir generated -schema-dir ../internal/generated -surface-file ../surface/resources_gen.go

// The descriptor emitter writes unifi/*_descriptor_gen.go from the mapping
// artifacts above, the generated schemas and the SDK structs: the mechanical
// half of each kit descriptor, and the whole of one whose every token the
// artifacts determine. A hand descriptor exists only where a surface carries
// judgment, and lays it over the generated list with resourcekit.Override.
//go:generate go run ../cmd/descriptor-emitter -mappings generated -descriptors ../unifi
