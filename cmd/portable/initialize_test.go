package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInitializeRefusesUnknownAndRepeatedState(t *testing.T) {
	root := t.TempDir()
	m := bundle{Schema: 1, Manager: "releases/test/llamactl.exe", Engine: "engines/test/llama-server.exe", Files: map[string]string{}}
	for _, p := range []string{m.Manager, m.Engine} {
		target := filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(target), 0700)
		os.WriteFile(target, []byte("test fixture"), 0600)
		m.Files[p], _ = fileHash(target)
	}
	b, _ := json.Marshal(m)
	os.WriteFile(filepath.Join(root, "manifest.json"), b, 0600)
	protect := func(b []byte) ([]byte, error) { return b, nil }
	if err := initialize(root, 18090, 18100, 18110, protect); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(root, "daily/config.json"))
	if err := initialize(root, 18091, 18100, 18110, protect); err == nil {
		t.Fatal("overwrote existing state")
	}
	after, _ := os.ReadFile(filepath.Join(root, "daily/config.json"))
	if string(before) != string(after) {
		t.Fatal("state changed")
	}
	var cfg map[string]any
	if err := json.Unmarshal(before, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["data_dir"] != filepath.Join(root, "state", "daily") {
		t.Fatal(cfg)
	}
	bad := t.TempDir()
	os.WriteFile(filepath.Join(bad, "manifest.json"), b, 0600)
	os.Mkdir(filepath.Join(bad, "state"), 0700)
	os.WriteFile(filepath.Join(bad, "state", "unknown.db"), []byte("preserve"), 0600)
	if err := initialize(bad, 18090, 18100, 18110, protect); err == nil {
		t.Fatal("accepted unknown installation")
	}
	if data, _ := os.ReadFile(filepath.Join(bad, "state", "unknown.db")); string(data) != "preserve" {
		t.Fatal("unknown data changed")
	}
}
