// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"oddparts.dev/terraform-provider-unifi/unifi"
)

//go:generate go tool tfplugindocs generate -provider-name unifi
//go:generate go run ./cmd/readme-versions -readme README.md
func main() {
	var debug bool

	flag.BoolVar(
		&debug,
		"debug",
		false,
		"set to true to run the provider with support for debuggers like delve",
	)
	flag.Parse()

	opts := providerserver.ServeOpts{
		Address: "registry.terraform.io/oddparts/unifi",
		Debug:   debug,
	}

	err := providerserver.Serve(context.Background(), func() provider.Provider { return unifi.New() }, opts)
	if err != nil {
		log.Fatal(err.Error())
	}
}
