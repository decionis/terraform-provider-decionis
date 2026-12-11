// Command terraform-provider-decionis serves the Decionis Terraform provider.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/decionis/terraform-provider-decionis/internal/provider"
)

// Registry docs: go generate ./... formats the examples and writes docs/ from templates/,
// examples/ and the schema. It needs terraform on PATH; tfplugindocs is pinned in tools/go.mod.
//go:generate terraform fmt -recursive ./examples/
//go:generate go -C tools run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-dir .. --provider-name decionis --rendered-provider-name Decionis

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
