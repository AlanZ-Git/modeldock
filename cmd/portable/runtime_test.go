package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChildEnvironmentIsolation(t *testing.T) {
	root := t.TempDir()
	env := childEnvironment([]string{"PATH=untrusted", "LLAMACTL_PORT=8080", "LLAMA_API_KEY=secret", "HOME=outside", "USERPROFILE=outside", "SYSTEMROOT=C:\\Windows", "OTHER=keep"}, root, "test-key")
	values := map[string]string{}
	for _, v := range env {
		for n, c := range v {
			if c == '=' {
				values[v[:n]] = v[n+1:]
				break
			}
		}
	}
	if values["LLAMACTL_PORT"] != "" || values["LLAMA_API_KEY"] != "" {
		t.Fatal("inherited override")
	}
	if values["LLAMACTL_CONFIG_PATH"] != filepath.Join(root, "daily", "config.json") || values["USERPROFILE"] == "outside" {
		t.Fatal("escaped root")
	}
	if values["LLAMACTL_MANAGEMENT_KEYS"] != "test-key" {
		t.Fatal("missing key")
	}
	if values["PROGRAMDATA"] != filepath.Join(root, "state", "daily", "home") {
		t.Fatal("global configuration search not isolated")
	}
	if values["PATH"] == "untrusted" {
		t.Fatal("inherited executable search")
	}
}
func TestBundleTamperingAndConfigurationDrift(t *testing.T) {
	root := t.TempDir()
	if _, err := verifyBundle(root); err == nil {
		t.Fatal("missing manifest accepted")
	}
	os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"schema":1,"manager":"../evil","engine":"e","files":{"../evil":"bad","e":"bad"}}`), 0600)
	if _, err := verifyBundle(root); err == nil {
		t.Fatal("escape accepted")
	}
}
