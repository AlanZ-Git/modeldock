package manager

import (
	"llamactl/pkg/instance"
	"llamactl/pkg/resources"
	"math"
	"time"
)

func checkN1Capacity(required *N1Capacity, snapshot resources.Snapshot, available bool) error {
	if required == nil {
		return protocolError("invalid_required_capacity")
	}
	if required.RAMMiB < 0 || required.RAMMiB > 1<<30 || len(required.GPUFreeMiB) > 16 {
		return protocolError("invalid_required_capacity")
	}
	for id, floor := range required.GPUFreeMiB {
		if id < 0 || id >= 16 || floor < 1 || floor > 1<<30 {
			return protocolError("invalid_required_capacity")
		}
	}
	if required.RAMMiB == 0 && len(required.GPUFreeMiB) == 0 {
		return protocolError("invalid_required_capacity")
	}
	valid := func(metric resources.Metric, floor int64) bool {
		return metric.Available && !metric.Stale && metric.Unit == "bytes" && metric.Value != nil && !math.IsNaN(*metric.Value) && !math.IsInf(*metric.Value, 0) && metric.SampledAt != nil && time.Since(*metric.SampledAt) >= 0 && time.Since(*metric.SampledAt) <= 15*time.Second && *metric.Value >= float64(floor)*1048576
	}
	if !available || snapshot.Stale {
		return protocolError("required_capacity_unknown_or_insufficient")
	}
	if required.RAMMiB > 0 && !valid(snapshot.Memory.Available, required.RAMMiB) {
		return protocolError("required_capacity_unknown_or_insufficient")
	}
	for id, floor := range required.GPUFreeMiB {
		found := false
		if snapshot.GPU.Available && !snapshot.GPU.Stale {
			for _, d := range snapshot.GPU.Devices {
				if d.Index == id && valid(d.MemoryFree, floor) {
					found = true
				}
			}
		}
		if !found {
			return protocolError("required_capacity_unknown_or_insufficient")
		}
	}
	return nil
}

func n1CapacityFailure(code string) bool {
	return code == "required_capacity_unknown_or_insufficient" || code == "capacity_target_unknown"
}

// A deliberately minimal availability baseline, not a peak-memory estimator.
// The caller may add devices or raise floors, never remove the server baseline.
func (im *instanceManager) n1EvaluationCapacity(inst *instance.Instance, opts *instance.Options, client *N1Capacity, fit bool) error {
	required := &N1Capacity{RAMMiB: 1, GPUFreeMiB: map[int]int64{}}
	if client != nil {
		if client.RAMMiB < 0 || client.RAMMiB > 1<<30 || len(client.GPUFreeMiB) > 16 {
			return protocolError("invalid_required_capacity")
		}
		required.RAMMiB = max(required.RAMMiB, client.RAMMiB)
		for id, floor := range client.GPUFreeMiB {
			if id < 0 || id >= 16 || floor < 1 || floor > 1<<30 {
				return protocolError("invalid_required_capacity")
			}
			required.GPUFreeMiB[id] = floor
		}
	}
	devices, err := inst.N1CapacityDevices(opts, fit)
	if err != nil {
		return err
	}
	for _, id := range devices {
		required.GPUFreeMiB[id] = max(required.GPUFreeMiB[id], 1)
	}
	s, ok := im.ResourceSnapshot()
	return checkN1Capacity(required, s, ok)
}
