// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	cases := []struct {
		name, in string
		code     int
	}{
		{"allowed", "a,u,MIT\nb,u,MPL-2.0\nc,u,BSD-3-Clause\n", 0},
		{"gpl", "a,u,MIT\nb,u,GPL-3.0\n", 1},
		{"unknown", "a,u,Unknown\n", 1},
		{"empty licence", "a,u,\n", 1},
		{"empty report", "", 2},
		{"short row", "a,u\n", 2},
		{"empty module", ",u,MIT\n", 2},
		{"broken csv", "a,\"u,MIT\n", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if got := run(strings.NewReader(tc.in), &out, &errOut); got != tc.code {
				t.Fatalf("code %d want %d (%s)", got, tc.code, errOut.String())
			}
		})
	}
}
