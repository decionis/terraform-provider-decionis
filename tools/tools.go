//go:build tools

// Package tools pins the documentation generator. It is its own module, so the generator's
// dependencies never enter the provider's build. main.go runs it through go generate.
package tools

import (
	_ "github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs"
)
