package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateHostConfigAndInitFailureAtomicity(t *testing.T) {
	root := t.TempDir()
	m := bundle{Manager: "releases/a.exe", Engine: "engines/b.exe"}
	var cfg map[string]any
	if e := json.Unmarshal(configBytes(root, "192.168.1.20", m, 8080, 8100, 8200), &cfg); e != nil {
		t.Fatal(e)
	}
	server := cfg["server"].(map[string]any)
	if server["host"] != "192.168.1.20" || server["allowed_origins"].([]any)[0] != "http://192.168.1.20:8080" {
		t.Fatal(server)
	}
	if err := initializeHost(root, "0.0.0.0", 8080, 8100, 8200, nil); err == nil {
		t.Fatal("wildcard accepted")
	}
	if _, e := os.Stat(filepath.Join(root, "daily")); !os.IsNotExist(e) {
		t.Fatal("invalid init wrote state")
	}
}
func TestManifestHashMismatch(t *testing.T) {
	root := t.TempDir()
	m := bundle{Schema: 1, Manager: "m.exe", Engine: "e.exe", Files: map[string]string{"m.exe": "bad", "e.exe": "bad"}}
	os.WriteFile(filepath.Join(root, "manifest.json"), jsonBytes(m), 0600)
	os.WriteFile(filepath.Join(root, "m.exe"), []byte("synthetic"), 0600)
	if _, e := verifyBundle(root); e == nil {
		t.Fatal("tamper accepted")
	}
}
