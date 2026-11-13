// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

type terraformState = terraform.State

var errReplaced = errors.New("the resource kept its ID; expected a replacement")

// importID builds "<a>/<b>" from two attributes of a resource in state.
func importID(name, a, b string) func(*terraform.State) (string, error) {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return "", fmt.Errorf("%s not in state", name)
		}
		return rs.Primary.Attributes[a] + "/" + rs.Primary.Attributes[b], nil
	}
}
