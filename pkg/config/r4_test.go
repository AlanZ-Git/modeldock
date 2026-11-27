package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadProfilePINFileReloadAndFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "software.yaml")
	cfg := AppConfig{ConfigPath: path, LoadProfiles: LoadProfilesConfig{AdminPIN: "9999"}}
	for _, tc := range []struct {
		yaml, pin string
		ok        bool
	}{
		{"load_profiles:\n  admin_pin: \"0042\"\n", "0042", true},
		{"load_profiles:\n  admin_pin: \"0042\"\n", "42", false},
		{"load_profiles:\n  admin_pin: \"0042\"\n", "００４２", false},
		{"load_profiles:\n  admin_pin: \"0042\"\n", "0043", false},
		{"load_profiles:\n  admin_pin: \"0017\"\n", "0042", false},
		{"load_profiles:\n  admin_pin: \"0017\"\n", "0017", true},
		{"load_profiles:\n  admin_pin: 1234\n", "1234", false},
		{"load_profiles:\n  admin_pin: \"\"\n", "0042", false},
		{"{}", "9999", false},
		{"[broken", "9999", false},
		{"load_profiles:\n  admin_pin: \"0042\"\n  admin_pin: \"9999\"\n", "9999", false},
		{"load_profiles:\n  admin_pin: \"0042\"\nload_profiles:\n  admin_pin: \"9999\"\n", "9999", false},
	} {
		if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
			t.Fatal(err)
		}
		if got := cfg.CheckLoadProfilePIN(tc.pin); got != tc.ok {
			t.Fatalf("PIN fixture outcome %v want %v", got, tc.ok)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckLoadProfilePIN("9999") {
		t.Fatal("missing selected file fell back to memory")
	}
}

func TestGPUUUIDConfiguration(t *testing.T) {
	uuid := "GPU-00000000-0000-0000-0000-000000000002"
	for _, bad := range [][]string{{"0"}, {"GPU-0"}, {uuid, uuid}, {"GPU-abcdef00-0000-0000-0000-000000000002", "GPU-ABCDEF00-0000-0000-0000-000000000002"}, {"GPU-00000000-0000-0000-0000-00000000000z"}} {
		if (GPUConfig{DeviceUUIDs: bad}).Validate() == nil {
			t.Fatal("accepted invalid mapping", bad)
		}
	}
	if (GPUConfig{}).Environment() != nil {
		t.Fatal("empty configuration guessed a GPU")
	}
	g := GPUConfig{DeviceUUIDs: []string{uuid}}
	if g.Validate() != nil || g.Environment()["CUDA_VISIBLE_DEVICES"] != uuid || g.Environment()["CUDA_DEVICE_ORDER"] != "PCI_BUS_ID" {
		t.Fatal("mapping not applied")
	}
}

func TestPublicConfigExplicitAllowlist(t *testing.T) {
	const secret = "SYNTHETIC-MUST-NOT-LEAK"
	cfg := AppConfig{ConfigPath: secret, DataDir: secret, LoadProfiles: LoadProfilesConfig{AdminPIN: "0042"}}
	cfg.Backends.LlamaCpp = BackendSettings{Command: "public-engine", Args: []string{secret}, Environment: map[string]string{"TOKEN": secret}, ResponseHeaders: map[string]string{"Secret": secret}}
	cfg.Auth.ManagementKeys = []string{secret}
	cfg.Server.ResponseHeaders = map[string]string{"Secret": secret}
	out, err := cfg.SanitizedCopy()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) || strings.Contains(string(b), "0042") || !strings.Contains(string(b), "public-engine") {
		t.Fatal("public allowlist violated")
	}
	path := filepath.Join(t.TempDir(), "absent.yaml")
	if _, err = LoadConfig(path); err == nil {
		t.Fatal("selected missing config did not fail closed")
	}
}
