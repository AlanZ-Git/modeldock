package manager

import (
	"strings"

	"llamactl/pkg/instance"
	"llamactl/pkg/resources"
)

type GPUSelection struct {
	Configured []string           `json:"configured_device_uuids"`
	Status     string             `json:"status"`
	Reason     string             `json:"reason"`
	Resolved   []resources.Device `json:"resolved_devices"`
}

func configuredGPUDevices(s resources.Snapshot, uuids []string) ([]resources.Device, error) {
	if s.GPU.Stale || !s.GPU.Available {
		return nil, protocolError("capacity_target_unknown")
	}
	devices := []resources.Device{}
	for _, uuid := range uuids {
		found := false
		for _, d := range s.GPU.Devices {
			if strings.EqualFold(d.UUID, uuid) {
				devices = append(devices, d)
				found = true
				break
			}
		}
		if !found {
			return nil, protocolError("capacity_target_unknown")
		}
	}
	return devices, nil
}

func (im *instanceManager) resolveConfiguredGPU() ([]int, error) {
	s, _ := im.ResourceSnapshot()
	devices, err := configuredGPUDevices(s, im.globalConfig.GPU.DeviceUUIDs)
	if err != nil {
		return nil, err
	}
	ids := []int{}
	for _, d := range devices {
		ids = append(ids, d.Index)
	}
	return ids, nil
}
func (im *instanceManager) GPUSelection() GPUSelection {
	out := GPUSelection{Configured: append([]string{}, im.globalConfig.GPU.DeviceUUIDs...), Status: "unknown", Reason: "no_software_override_backend_environment_or_runtime_default", Resolved: []resources.Device{}}
	if len(out.Configured) == 0 {
		return out
	}
	out.Reason = "configured_devices_not_freshly_resolved"
	s, _ := im.ResourceSnapshot()
	devices, err := configuredGPUDevices(s, out.Configured)
	if err != nil {
		return out
	}
	out.Resolved = devices
	out.Status = "resolved"
	out.Reason = "nvidia_smi_uuid_match_not_running_process_attestation"
	return out
}

// Stage sampling selects the same target mapping as child admission. Unknown
// mappings remain unknown rather than showing another GPU's free-memory margin.
func (im *instanceManager) stageSnapshot(inst *instance.Instance) (resources.Snapshot, bool) {
	s, ok := im.ResourceSnapshot()
	if !ok {
		return s, false
	}
	ids, err := inst.N1CapacityDevices(inst.GetOptions(), false)
	selected := []resources.Device{}
	if err == nil && len(ids) > 0 && len(im.globalConfig.GPU.DeviceUUIDs) > 0 {
		// Resolve identity and metrics from this same snapshot, not a newer cache
		// publication whose indices may differ from the snapshot being reported.
		selected, err = configuredGPUDevices(s, im.globalConfig.GPU.DeviceUUIDs)
	} else if err == nil {
		for _, d := range s.GPU.Devices {
			for _, id := range ids {
				if d.Index == id {
					selected = append(selected, d)
				}
			}
		}
		if len(selected) != len(ids) {
			err = protocolError("capacity_target_unknown")
		}
	}
	if err != nil {
		s.GPU.Devices = nil
		s.GPU.Available = false
		s.GPU.Reason = "capacity_target_unknown"
		return s, true
	}
	s.GPU.Devices = selected
	if len(ids) == 0 {
		s.GPU.Reason = "cpu_target_no_gpu_margin"
	}
	return s, true
}
