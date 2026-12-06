// Command terraform-provider-decionis serves the Decionis Terraform provider.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/decionis/terraform-provider-decionis/internal/provider"
)

// Set by the release build.
var version = "dev"

func main() {
	debug := flag.Bool("debug", false, "run with support for debuggers such as delve")
	flag.Parse()
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/decionis/decionis",
		Debug:   *debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
