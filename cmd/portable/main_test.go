package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfinedPath(t *testing.T) {
	root := t.TempDir()
	if _, err := confinedPath(root, "releases/manager/llamactl.exe"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside", filepath.Join(root, "absolute"), ".", ""} {
		if _, err := confinedPath(root, name); err == nil {
			t.Fatalf("accepted unsafe path %q", name)
		}
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err == nil {
		if _, err := confinedPath(root, "link/file"); err == nil {
			t.Fatal("accepted symlink")
		}
	}
}
