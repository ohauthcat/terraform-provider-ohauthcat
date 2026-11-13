// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryGoFileHasLicenceHeader keeps the MPL-2.0 header on every Go
// source in the repository.
func TestEveryGoFileHasLicenceHeader(t *testing.T) {
	root := filepath.Join("..", "..")
	want := []byte("// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED\n// SPDX-License-Identifier: MPL-2.0\n")
	n := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") && p != root || d.Name() == "bin") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		src, err := os.ReadFile(p) //nolint:gosec // walks this repository's own sources
		if err != nil {
			return err
		}
		n++
		if !bytes.HasPrefix(src, want) {
			t.Errorf("%s has no MPL-2.0 header", p)
		}
		return nil
	})
	if err != nil || n == 0 {
		t.Fatalf("walk: %v (%d files)", err, n)
	}
}
