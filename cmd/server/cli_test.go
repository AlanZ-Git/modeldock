package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLIArguments(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		handled bool
		code    int
		text    string
	}{
		{"server", nil, false, 0, ""},
		{"help", []string{"--help"}, true, 0, "LLAMACTL_CONFIG_PATH"},
		{"short-help", []string{"-h"}, true, 0, "Usage:"},
		{"version", []string{"--version"}, true, 0, "llamactl version: " + version},
		{"unknown", []string{"--config"}, true, 2, "unsupported argument"},
		{"positional", []string{"start"}, true, 2, "unsupported argument"},
		{"help-unknown", []string{"--help", "--bogus"}, true, 2, "expected one option"},
		{"version-unknown", []string{"--version", "--bogus"}, true, 2, "expected one option"},
		{"combined", []string{"--help", "--version"}, true, 2, "expected one option"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, err bytes.Buffer
			handled, code := handleCLI(tc.args, &out, &err)
			if handled != tc.handled || code != tc.code || !strings.Contains(out.String()+err.String(), tc.text) {
				t.Fatalf("handled=%v code=%d stdout=%q stderr=%q", handled, code, &out, &err)
			}
			if code == 0 && err.Len() != 0 || code != 0 && out.Len() != 0 {
				t.Fatal("wrong output stream")
			}
		})
	}
}
