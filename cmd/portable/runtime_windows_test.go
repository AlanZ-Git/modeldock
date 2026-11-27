//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPIRoundtrip(t *testing.T) {
	plain := []byte("synthetic-test-not-a-real-credential")
	blob, e := protectSecret(plain)
	if e != nil {
		t.Fatal(e)
	}
	if string(blob) == string(plain) {
		t.Fatal("plaintext stored")
	}
	back, e := unprotectSecret(blob)
	if e != nil || string(back) != string(plain) {
		t.Fatal("DPAPI roundtrip failed", e)
	}
}
func TestRejectForeignProcessIdentity(t *testing.T) {
	root := t.TempDir()
	r := runtimeRecord{PID: os.Getpid(), Executable: filepath.Join(root, "foreign.exe"), Created: 1}
	if h, e := openExactProcess(r); e == nil {
		h.Close()
		t.Fatal("accepted foreign process")
	}
}
