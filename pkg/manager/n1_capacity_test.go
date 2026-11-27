package manager

import (
	"encoding/json"
	"llamactl/pkg/resources"
	"reflect"
	"testing"
	"time"
)

func TestN1CapacityNativeTarget(t *testing.T) {
	_, inst, _, _ := p3Manager(t)
	for _, tc := range []struct {
		name, layers, overrides, visible, order, projector string
		want                                               []int
		fail                                               bool
	}{
		{name: "CPU", layers: "0"},
		{name: "CPU_no_mapping", layers: "0", visible: "GPU-not-an-index"},
		{name: "default_ambiguous", fail: true},
		{name: "null_is_default_not_CPU", layers: "null", fail: true},
		{name: "GPU_no_mapping", layers: "1", fail: true},
		{name: "wrong_order", layers: "1", visible: "0", fail: true},
		{name: "UUID_unsupported", layers: "1", visible: "GPU-uuid", order: "PCI_BUS_ID", fail: true},
		{name: "duplicates", layers: "1", visible: "0,0", order: "PCI_BUS_ID", fail: true},
		{name: "indexed_GPU", layers: "1", visible: "2", order: "PCI_BUS_ID", want: []int{2}},
		{name: "default_GPU", visible: "2", order: "PCI_BUS_ID", want: []int{2}},
		{name: "all_visible_conservative", layers: "999", visible: "2,0", order: "PCI_BUS_ID", want: []int{2, 0}},
		{name: "override_is_GPU_even_zero_layers", layers: "0", overrides: `blk\.0\.ffn_down.*=CUDA0`, visible: "2", order: "PCI_BUS_ID", want: []int{2}},
		{name: "CPU_override", layers: "0", overrides: `blk\.0\.ffn_down.*=CPU`},
		{name: "projector_not_assumed_CPU", layers: "0", projector: "approved-projector", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := inst.GetOptions().Clone()
			if err != nil {
				t.Fatal(err)
			}
			opts.Control.Target = "alpha"
			m := opts.Control.Models["alpha"]
			m.Parameters = map[string]json.RawMessage{}
			if tc.layers != "" {
				m.Parameters["gpu_layers"] = json.RawMessage(tc.layers)
			}
			if tc.overrides != "" {
				m.Parameters["tensor_overrides"], _ = json.Marshal(tc.overrides)
			}
			m.Projector = tc.projector
			opts.Control.Models["alpha"] = m
			opts.Environment = map[string]string{"CUDA_VISIBLE_DEVICES": tc.visible, "CUDA_DEVICE_ORDER": tc.order}
			got, err := inst.N1CapacityDevices(opts, false)
			if (err != nil) != tc.fail || err == nil && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("target=%v err=%v want=%v fail=%v", got, err, tc.want, tc.fail)
			}
		})
	}
}

func TestRequiredCapacityUnknownFailsClosed(t *testing.T) {
	now := time.Now()
	metric := resources.Metric{Available: true, Value: resources.Number(2 << 30), SampledAt: &now, Unit: "bytes"}
	good := resources.Snapshot{Memory: resources.Memory{Available: metric}, GPU: resources.GPU{Available: true, Devices: []resources.Device{{Index: 0, MemoryFree: metric}}}}
	required := &N1Capacity{RAMMiB: 1024, GPUFreeMiB: map[int]int64{0: 1024}}
	if err := checkN1Capacity(required, good, true); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"absent", "stale", "nil", "unavailable", "zero", "device_missing", "expired"} {
		t.Run(mode, func(t *testing.T) {
			s := good
			s.GPU.Devices = append([]resources.Device{}, good.GPU.Devices...)
			ok := true
			switch mode {
			case "absent":
				ok = false
			case "stale":
				s.Stale = true
			case "nil":
				s.Memory.Available.Value = nil
			case "unavailable":
				s.Memory.Available.Available = false
			case "zero":
				s.Memory.Available.Value = resources.Number(0)
			case "device_missing":
				s.GPU.Devices = nil
			case "expired":
				old := now.Add(-time.Minute)
				s.Memory.Available.SampledAt = &old
			}
			if checkN1Capacity(required, s, ok) == nil {
				t.Fatal("unknown capacity admitted")
			}
		})
	}
}
