// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

// Command licensegate checks the CSV that `go-licenses report` writes
// (module,url,licence) for the provider binary. Every dependency must carry
// a licence on the allowlist; anything else, including an undetected
// licence, fails.
package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// allowed lists the licences the provider binary may ship. MPL-2.0 covers
// the HashiCorp plugin libraries every Terraform provider links.
var allowed = map[string]bool{
	"MIT": true, "ISC": true, "Apache-2.0": true,
	"BSD-2-Clause": true, "BSD-3-Clause": true, "MPL-2.0": true,
}

type finding struct{ module, license string }

func check(r io.Reader) ([]finding, int, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	var bad []finding
	rows := 0
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, rows, fmt.Errorf("malformed report: %w", err)
		}
		if len(rec) != 3 || strings.TrimSpace(rec[0]) == "" {
			return nil, rows, fmt.Errorf("malformed report row %d", rows+1)
		}
		rows++
		lic := strings.TrimSpace(rec[2])
		if !allowed[lic] {
			bad = append(bad, finding{strings.TrimSpace(rec[0]), lic})
		}
	}
	if rows == 0 {
		return nil, 0, errors.New("empty report")
	}
	return bad, rows, nil
}

func run(in io.Reader, stdout, stderr io.Writer) int {
	bad, rows, err := check(in)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "licensegate:", err)
		return 2
	}
	for _, f := range bad {
		lic := f.license
		if lic == "" {
			lic = "(none detected)"
		}
		_, _ = fmt.Fprintf(stderr, "licensegate: %s has licence %s, which is not allowed\n", f.module, lic)
	}
	if len(bad) > 0 {
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "licensegate: %d dependencies, all allowed\n", rows)
	return 0
}

func main() { os.Exit(run(os.Stdin, os.Stdout, os.Stderr)) }
