// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

// Command terraform-provider-ohauthcat serves the OhAuthCat Terraform provider.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/provider"
)

// version is set by the release build.
var version = "dev"

//go:generate go tool tfplugindocs generate --provider-name ohauthcat

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers")
	flag.Parse()
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/ohauthcat/ohauthcat",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
