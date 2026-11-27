package config

import (
	"crypto/subtle"
	"os"

	"gopkg.in/yaml.v3"
)

type LoadProfilesConfig struct {
	// This is an accidental-deletion guard, not an authentication credential.
	// No default and no JSON/public representation.
	AdminPIN string `yaml:"admin_pin" json:"-"`
}

func validAdminPIN(pin string) bool {
	if len(pin) != 4 {
		return false
	}
	for i := range pin {
		if pin[i] < '0' || pin[i] > '9' {
			return false
		}
	}
	return true
}

// Read only the PIN from the selected software config on every deletion. File
// holders can change/unconfigure it without restarting or exposing it via APIs.
func (cfg *AppConfig) CheckLoadProfilePIN(pin string) bool {
	expected := cfg.LoadProfiles.AdminPIN
	if cfg.ConfigPath != "" {
		b, e := os.ReadFile(cfg.ConfigPath)
		if e != nil {
			return false
		}
		var doc yaml.Node
		if yaml.Unmarshal(b, &doc) != nil || len(doc.Content) != 1 {
			return false
		}
		root := doc.Content[0]
		if root.Kind != yaml.MappingNode {
			return false
		}
		expected = ""
		sections, pins := 0, 0
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value != "load_profiles" {
				continue
			}
			sections++
			node := root.Content[i+1]
			if sections != 1 || node.Kind != yaml.MappingNode {
				return false
			}
			for j := 0; j+1 < len(node.Content); j += 2 {
				if node.Content[j].Value == "admin_pin" {
					pins++
					v := node.Content[j+1]
					if pins != 1 || v.Kind != yaml.ScalarNode || v.Tag != "!!str" {
						return false
					}
					expected = v.Value
				}
			}
		}
	}
	return validAdminPIN(pin) && validAdminPIN(expected) && subtle.ConstantTimeCompare([]byte(pin), []byte(expected)) == 1
}
