package config

import (
	"fmt"
	"strings"
)

// UUIDs bind CUDA children to physical devices independently of CUDA enumeration
// order. nvidia-smi indices alone are not CUDA ordinals. Empty means no override:
// existing explicit backend/instance environment remains authoritative/unknown.
type GPUConfig struct {
	DeviceUUIDs []string              `yaml:"device_uuids,omitempty" json:"device_uuids"`
	Resolve     func() ([]int, error) `yaml:"-" json:"-"`
}

func (g GPUConfig) Validate() error {
	if len(g.DeviceUUIDs) > 16 {
		return fmt.Errorf("invalid GPU selection")
	}
	seen := map[string]bool{}
	for _, v := range g.DeviceUUIDs {
		if len(v) != 40 || !strings.HasPrefix(v, "GPU-") || seen[strings.ToLower(v)] {
			return fmt.Errorf("invalid GPU selection")
		}
		for j, c := range v[4:] {
			if j == 8 || j == 13 || j == 18 || j == 23 {
				if c != '-' {
					return fmt.Errorf("invalid GPU selection")
				}
			} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return fmt.Errorf("invalid GPU selection")
			}
		}
		seen[strings.ToLower(v)] = true
	}
	return nil
}
func (g GPUConfig) Environment() map[string]string {
	if len(g.DeviceUUIDs) == 0 {
		return nil
	}
	return map[string]string{"CUDA_DEVICE_ORDER": "PCI_BUS_ID", "CUDA_VISIBLE_DEVICES": strings.Join(g.DeviceUUIDs, ",")}
}
