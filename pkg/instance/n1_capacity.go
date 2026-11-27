package instance

import (
	"encoding/json"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// N1CapacityDevices resolves a conservative superset of the actual accelerator
// target, never from client capacity declarations or a fit suggestion. Unknown
// placement is not CPU. This intentionally supports only CPU and indexed CUDA.
func (i *Instance) N1CapacityDevices(opts *Options, fit bool) ([]int, error) {
	unknown := func() ([]int, error) { return nil, controlError("capacity_target_unknown") }
	if opts == nil || opts.Control == nil {
		return unknown()
	}
	model, ok := opts.Control.Models[opts.Control.Target]
	if !ok {
		return unknown()
	}
	var env []string
	switch EngineName(opts.Control.Engine) {
	case "llama_cpp":
		cpu := !fit && string(model.Parameters["gpu_layers"]) == "0"
		var overrides string
		_ = json.Unmarshal(model.Parameters["tensor_overrides"], &overrides)
		if strings.Contains(overrides, "=CUDA") {
			cpu = false
		}
		if cpu && model.Projector == "" {
			return nil, nil
		}
		// Fit uses auto GPU placement, not the candidate's gpu_layers=0. Its
		// environment is the same isolated native environment as actual execution.
		env = mergeChildEnvironment(os.Environ(), true, runtime.GOOS, i.globalBackendSettings.LlamaCpp.Environment, opts.Environment)
		if fit {
			env = i.childEnvironment()
		}
	case "strata":
		cfg, err := strataConfig(model, opts.Control.Target)
		if err != nil {
			return nil, err
		}
		backend, _ := cfg["backend"].(string)
		args, _ := cfg["args"].([]string)
		if backend == "cpu" {
			for _, arg := range args {
				flag, _, _ := strings.Cut(arg, "=")
				switch flag {
				case "--device", "--peer-device", "--gpu", "--layer-split":
					return unknown()
				}
			}
			return nil, nil
		}
		if backend != "cuda" {
			return unknown()
		}
		env = mergeChildEnvironment(os.Environ(), true, runtime.GOOS, i.globalBackendSettings.Custom["strata"].Environment)
	default:
		return unknown()
	}
	if i.gpu != nil && len(i.gpu.DeviceUUIDs) > 0 {
		if i.gpu.Resolve == nil {
			return unknown()
		}
		ids, err := i.gpu.Resolve()
		if err != nil {
			return unknown()
		}
		return ids, nil
	}
	// A bounded, explicit physical index mapping avoids silently using device 0
	// or accepting a free reading for an unrelated GPU. Require the indexed CUDA
	// order used by the pinned Strata implementation. UUID/MIG/other backends are
	// deliberately unsupported rather than guessed from observed devices.
	values := map[string]string{}
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		values[key] = value
	}
	if values["CUDA_DEVICE_ORDER"] != "PCI_BUS_ID" {
		return unknown()
	}
	parts := strings.Split(values["CUDA_VISIBLE_DEVICES"], ",")
	if len(parts) > 16 {
		return unknown()
	}
	ids := make([]int, 0, len(parts))
	seen := map[int]bool{}
	for _, part := range parts {
		id, err := strconv.Atoi(part)
		if err != nil || id < 0 || id >= 16 || part != strconv.Itoa(id) || seen[id] {
			return unknown()
		}
		seen[id] = true
		ids = append(ids, id)
	}
	// Requiring every visible device is conservative for tensor splits, CUDA
	// overrides and peer tiers, including zero-weight split entries.
	return ids, nil
}
