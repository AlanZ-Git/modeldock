package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"llamactl/pkg/config"
	"llamactl/pkg/resources"

	"github.com/mattn/go-sqlite3"
)

// Explicit fixture observations, never host measurements or declared CUDA totals.
func syntheticN1Resources(context.Context) resources.Reading {
	now := time.Now()
	metric := resources.Metric{Available: true, Value: resources.Number(8 << 30), Unit: "bytes", SampledAt: &now, Source: "SYNTHETIC/available", Scope: "whole_device"}
	return resources.Reading{System: resources.SystemReading{At: now, Source: "SYNTHETIC/available", MemoryValid: true, MemoryTotal: 64 << 30, MemoryAvailable: 48 << 30}, GPU: resources.GPU{Available: true, Source: "SYNTHETIC/available", Scope: "whole_device", SampledAt: &now, Devices: []resources.Device{{Index: 0, MemoryFree: metric}}}, ProcessCoverage: "SYNTHETIC/not_OS_measurement"}
}

func capacityEvaluation(f *deploymentFixture, a map[string]any, engine string) map[string]any {
	req := n1Envelope(f, "capacity-floor")
	deployment := map[string]any{"context": 4096}
	if engine != "strata" {
		deployment["gpu_layers"] = 0
	}
	req["candidates"] = []any{map[string]any{"candidate_id": "one", "engine": engine, "artifact_id": a["artifact_id"], "artifact_manifest_digest": a["manifest_digest"], "deployment": deployment, "request": map[string]any{"template_version": "synthetic-v1", "parameters": map[string]any{"max_tokens": 8}}}}
	req["wall_seconds"], req["attempt_seconds"], req["cleanup_seconds"] = 60, 20, 5
	req["budget"] = map[string]any{"requests": 1, "tokens": 8, "bytes": 65536}
	req["notice_ref"], req["not_before"] = "SYNTHETIC/resource-floor", time.Now().Add(-time.Second).UnixMilli()
	req["fixture_version"], req["purpose"] = "synthetic-v1", "synthetic_only"
	ranges := map[string]any{"context": []int{4096, 4096}}
	if engine != "strata" {
		ranges["gpu_layers"] = []int{0, 0}
	}
	req["parameter_ranges"] = ranges
	return req
}

func capacityArtifact(t *testing.T, f *deploymentFixture) map[string]any {
	t.Helper()
	a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
	if pin := f.instance.GetOptions().Control.Models["alpha"].Strata; pin != nil {
		f.cfg.N1.StrataModels = map[string]config.StrataModel{a["manifest_digest"].(string): *pin}
		req := n1Envelope(f, "capacity-register-pin")
		req["artifact_id"] = a["artifact_id"]
		n1Call(t, f, "POST", "inventory/register", req, 200)
	}
	return a
}

// Real product HTTP/SQLite/owned process; only resources and engine are SYNTHETIC.
func TestN1CapacityFloorOmissionHTTP(t *testing.T) {
	f := strataFixture(t, "", func(context.Context) resources.Reading {
		return resources.Reading{System: resources.SystemReading{At: time.Now(), Source: "SYNTHETIC/unknown", MemoryReason: "synthetic unavailable"}}
	})
	a := capacityArtifact(t, f)
	req := capacityEvaluation(f, a, "strata")
	code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/evaluation-runs", req)
	if code == 202 {
		// Preserve the review's full counterexample, but release accepted work before failing.
		run := n1Call(t, f, "POST", "evaluation-runs", req, 202)
		id := run["run_id"].(string)
		attempt := n1Envelope(f, "capacity-attempt")
		attempt["seq"], attempt["candidate_id"], attempt["fixture_id"] = 1, "one", "SYNTHETIC"
		attempt["messages"] = []map[string]string{{"role": "user", "content": "SYNTHETIC"}}
		attempt["fixture_digest"] = n1MessageDigest(attempt["messages"])
		n1Call(t, f, "POST", "evaluation-runs/"+id+"/attempts", attempt, 202)
		n1Wait(t, f, "evaluation-runs/"+id+"/attempts/1", func(v map[string]any) bool { return v["receipt"] != nil })
		n1Call(t, f, "POST", "evaluation-runs/"+id+"/cancel", n1Envelope(f, "capacity-cancel"), 200)
		frozen := n1Wait(t, f, "evaluation-runs/"+id, func(v map[string]any) bool { return v["frozen_at"] != nil })
		t.Fatalf("CONTRACT FAILURE: unknown resources + omitted required_capacity accepted and attempted owned engine; process generation=%d cleanup=%v", f.instance.ControlSnapshot().ProcessGeneration, frozen["cleanup_state"])
	}
	if code < 400 || !strings.Contains(string(b), "required_capacity_unknown_or_insufficient") {
		t.Fatalf("unknown resources: %d %s", code, b)
	}
	assertCapacityZeroSpawn(t, f)
}

func assertCapacityZeroSpawn(t *testing.T, f *deploymentFixture) {
	t.Helper()
	if f.instance.IsRunning() || f.instance.ControlSnapshot().ProcessGeneration != 0 || f.count("/models/load") != 0 {
		t.Fatal("resource rejection spawned an engine")
	}
	if _, err := os.Stat(f.events); !os.IsNotExist(err) {
		t.Fatalf("synthetic native spawn log exists: %v", err)
	}
	if _, err := os.Stat(f.events + ".fit-spawn"); !os.IsNotExist(err) {
		t.Fatalf("synthetic fit spawn marker exists: %v", err)
	}
}

func waitCapacitySnapshot(f *deploymentFixture, predicate func(resources.Snapshot) bool) error {
	reader := f.manager.(interface {
		ResourceSnapshot() (resources.Snapshot, bool)
	})
	deadline := time.NewTimer(14 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		s, ok := reader.ResourceSnapshot()
		if ok && predicate(s) {
			return nil
		}
		select {
		case <-deadline.C:
			return fmt.Errorf("synthetic collector state not observed")
		case <-tick.C:
		}
	}
}

func capacityCandidate(req map[string]any) map[string]any {
	return req["candidates"].([]any)[0].(map[string]any)
}

func TestN1CapacityFloorUnknownHTTP(t *testing.T) {
	for _, engine := range []string{"llama_cpp", "strata"} {
		for _, mode := range []string{"unknown", "missing", "stale", "insufficient"} {
			t.Run(engine+"/"+mode, func(t *testing.T) {
				collect := func(ctx context.Context) resources.Reading {
					r := syntheticN1Resources(ctx)
					switch mode {
					case "unknown":
						r.System.MemoryValid = false
						r.System.MemoryReason = "SYNTHETIC/unavailable"
					case "missing":
						r.System = resources.SystemReading{Source: "SYNTHETIC/missing"}
					case "stale":
						r.System.At = time.Now().Add(-time.Minute)
					case "insufficient":
						r.System.MemoryAvailable = 1048575
					}
					return r
				}
				f := strataFixture(t, "", collect)
				a := capacityArtifact(t, f)
				if err := waitCapacitySnapshot(f, func(s resources.Snapshot) bool { return s.SampledAt != nil }); err != nil {
					t.Fatal(err)
				}
				for _, shape := range []string{"omitted", "null", "empty", "weak"} {
					req := capacityEvaluation(f, a, engine)
					req["idempotency_key"] = "negative-" + shape
					switch shape {
					case "null":
						req["required_capacity"] = nil
					case "empty":
						req["required_capacity"] = map[string]any{}
					case "weak":
						req["required_capacity"] = map[string]any{"ram_mib": 0, "gpu_free_mib": map[string]any{}}
					}
					code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/evaluation-runs", req)
					if code < 400 || !strings.Contains(string(b), "required_capacity_unknown_or_insufficient") {
						t.Fatalf("%s: %d %s", shape, code, b)
					}
					assertCapacityZeroSpawn(t, f)
				}
			})
		}
	}
}

func TestN1CapacityFloorActualGPUHTTP(t *testing.T) {
	for _, engine := range []string{"llama_cpp", "strata"} {
		for _, mode := range []string{"unknown", "missing", "stale", "wrong_index", "declared_total_only", "insufficient", "stronger_ram", "stronger_gpu", "client_unrelated_gpu"} {
			t.Run(engine+"/"+mode, func(t *testing.T) {
				collect := func(ctx context.Context) resources.Reading {
					r := syntheticN1Resources(ctx)
					switch mode {
					case "unknown":
						r.GPU.Available = false
					case "missing":
						r.GPU.Devices = nil
					case "stale":
						old := time.Now().Add(-time.Minute)
						r.GPU.Devices[0].MemoryFree.SampledAt = &old
					case "wrong_index":
						r.GPU.Devices[0].Index = 1
					case "declared_total_only":
						r.GPU.Devices[0].MemoryTotal = r.GPU.Devices[0].MemoryFree
						r.GPU.Devices[0].MemoryFree = resources.Metric{}
					case "insufficient":
						r.GPU.Devices[0].MemoryFree.Value = resources.Number(0)
					case "client_unrelated_gpu":
						r.GPU.Devices[0].Index = 1
					}
					return r
				}
				f := strataFixture(t, "", collect)
				a := capacityArtifact(t, f)
				if err := waitCapacitySnapshot(f, func(s resources.Snapshot) bool { return s.SampledAt != nil }); err != nil {
					t.Fatal(err)
				}
				req := capacityEvaluation(f, a, engine)
				if engine == "llama_cpp" {
					capacityCandidate(req)["deployment"].(map[string]any)["gpu_layers"] = 1
					req["parameter_ranges"].(map[string]any)["gpu_layers"] = []int{1, 1}
				}
				// A client that requests no GPU or another free GPU cannot remove target 0.
				req["required_capacity"] = map[string]any{"ram_mib": 1, "gpu_free_mib": map[string]any{}}
				switch mode {
				case "stronger_ram":
					req["required_capacity"] = map[string]any{"ram_mib": 65536}
				case "stronger_gpu":
					req["required_capacity"] = map[string]any{"gpu_free_mib": map[string]any{"0": 16384}}
				case "client_unrelated_gpu":
					req["required_capacity"] = map[string]any{"gpu_free_mib": map[string]any{"1": 1}}
				}
				code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/evaluation-runs", req)
				if code < 400 || !strings.Contains(string(b), "required_capacity_unknown_or_insufficient") {
					t.Fatalf("GPU target admitted: %d %s", code, b)
				}
				assertCapacityZeroSpawn(t, f)
			})
		}
	}
}

func setCapacityStrataBackend(t *testing.T, f *deploymentFixture, backend string) {
	t.Helper()
	m := f.instance.GetOptions().Control.Models["alpha"]
	b, err := os.ReadFile(m.Strata.Config)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if backend == "" {
		delete(cfg, "backend")
	} else {
		cfg["backend"] = backend
	}
	b, _ = json.Marshal(cfg)
	if err = os.WriteFile(m.Strata.Config, b, 0600); err != nil {
		t.Fatal(err)
	}
	m.Strata.ConfigSHA256 = syntheticDigest(t, m.Strata.Config)
}

func dispatchCapacityAttempt(t *testing.T, f *deploymentFixture, id string) {
	t.Helper()
	req := n1Envelope(f, "capacity-attempt")
	req["seq"], req["candidate_id"], req["fixture_id"] = 1, "one", "SYNTHETIC"
	req["messages"] = []map[string]string{{"role": "user", "content": "SYNTHETIC"}}
	req["fixture_digest"] = n1MessageDigest(req["messages"])
	n1Call(t, f, "POST", "evaluation-runs/"+id+"/attempts", req, 202)
}

func TestN1CapacityFloorCPUOnlyHTTP(t *testing.T) {
	for _, engine := range []string{"llama_cpp", "strata"} {
		t.Run(engine, func(t *testing.T) {
			f := strataFixture(t, "", func(ctx context.Context) resources.Reading {
				r := syntheticN1Resources(ctx)
				r.GPU = resources.GPU{Source: "SYNTHETIC/no-GPU", Reason: "no_GPU"}
				return r
			})
			setCapacityStrataBackend(t, f, "cpu")
			a := capacityArtifact(t, f)
			if err := waitCapacitySnapshot(f, func(s resources.Snapshot) bool { return s.Memory.Available.Available }); err != nil {
				t.Fatal(err)
			}
			before := f.instance.N1Configuration()
			req := capacityEvaluation(f, a, engine)
			req["required_capacity"] = map[string]any{}
			run := n1Call(t, f, "POST", "evaluation-runs", req, 202)
			id := run["run_id"].(string)
			dispatchCapacityAttempt(t, f, id)
			result := n1Wait(t, f, "evaluation-runs/"+id+"/attempts/1", func(v map[string]any) bool { return v["receipt"] != nil })
			if result["receipt"].(map[string]any)["state"] != "succeeded" {
				t.Fatal(result)
			}
			n1Call(t, f, "POST", "evaluation-runs/"+id+"/finish", n1Envelope(f, "finish"), 200)
			frozen := n1Wait(t, f, "evaluation-runs/"+id, func(v map[string]any) bool { return v["frozen_at"] != nil })
			if frozen["state"] != "succeeded" || frozen["cleanup_state"] != "released" {
				t.Fatal(frozen)
			}
			n1Call(t, f, "POST", "evaluation-runs/"+id+"/restore", n1Envelope(f, "restore"), 200)
			if !reflect.DeepEqual(before, f.instance.N1Configuration()) {
				t.Fatal("original config not restored")
			}
		})
	}
}

func TestN1CapacityFloorTargetAndFitHTTP(t *testing.T) {
	for _, mode := range []string{"native_default", "native_null", "strata_no_backend", "strata_other_backend", "fit_GPU_unknown", "later_GPU_candidate"} {
		t.Run(mode, func(t *testing.T) {
			f := strataFixture(t, "", func(ctx context.Context) resources.Reading {
				r := syntheticN1Resources(ctx)
				r.GPU = resources.GPU{Source: "SYNTHETIC/unknown"}
				return r
			})
			if mode == "strata_no_backend" {
				setCapacityStrataBackend(t, f, "")
			}
			if mode == "strata_other_backend" {
				setCapacityStrataBackend(t, f, "hip")
			}
			a := capacityArtifact(t, f)
			engine := "llama_cpp"
			if strings.HasPrefix(mode, "strata_") {
				engine = "strata"
			}
			req := capacityEvaluation(f, a, engine)
			deployment := capacityCandidate(req)["deployment"].(map[string]any)
			want := "required_capacity_unknown_or_insufficient"
			switch mode {
			case "native_default":
				delete(deployment, "gpu_layers")
			case "native_null":
				deployment["gpu_layers"] = nil
			case "strata_no_backend", "strata_other_backend":
				want = "capacity_target_unknown"
			case "fit_GPU_unknown":
				enableSyntheticFit(t, f)
				req["fit"] = map[string]any{"gpu_free_margin_mib": 128}
			case "later_GPU_candidate":
				second := map[string]any{}
				for k, v := range capacityCandidate(req) {
					second[k] = v
				}
				second["candidate_id"] = "two"
				second["deployment"] = map[string]any{"context": 4096, "gpu_layers": 1}
				req["candidates"] = append(req["candidates"].([]any), second)
				req["parameter_ranges"].(map[string]any)["gpu_layers"] = []int{0, 1}
			}
			if err := waitCapacitySnapshot(f, func(s resources.Snapshot) bool { return s.Memory.Available.Available }); err != nil {
				t.Fatal(err)
			}
			code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/evaluation-runs", req)
			if code < 400 || !strings.Contains(string(b), want) {
				t.Fatalf("target/fit bypass: %d %s", code, b)
			}
			assertCapacityZeroSpawn(t, f)
		})
	}
}

// SQLite's stage insertion is a deterministic barrier AFTER candidate apply and
// BEFORE the actual start/fit call. The real shared sampler must publish unknown
// resources before the barrier releases; no sleeps infer the race outcome.
func TestN1CapacityFloorPreSpawnHTTP(t *testing.T) {
	for _, mode := range []string{"llama_cpp", "strata", "fit"} {
		t.Run(mode, func(t *testing.T) {
			var unknown atomic.Bool
			f := strataFixture(t, "", func(ctx context.Context) resources.Reading {
				r := syntheticN1Resources(ctx)
				if unknown.Load() {
					r.System.MemoryValid = false
					r.System.MemoryReason = "SYNTHETIC/changed_to_unknown"
					r.GPU.Available = false
				}
				return r
			})
			f.front.Client().Timeout = 25 * time.Second
			a := capacityArtifact(t, f)
			before := f.instance.N1Configuration()
			if err := waitCapacitySnapshot(f, func(s resources.Snapshot) bool { return s.Memory.Available.Available }); err != nil {
				t.Fatal(err)
			}
			f.n1DB.SetMaxOpenConns(1)
			conn, err := f.n1DB.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var barrier atomic.Bool
			err = conn.Raw(func(raw any) error {
				return raw.(*sqlite3.SQLiteConn).RegisterFunc("synthetic_resource_barrier", func() (int, error) {
					unknown.Store(true)
					if e := waitCapacitySnapshot(f, func(s resources.Snapshot) bool { return s.Memory.Available.Reason == "SYNTHETIC/changed_to_unknown" }); e != nil {
						return 0, e
					}
					barrier.Store(true)
					return 0, nil
				}, false)
			})
			conn.Close()
			if err != nil {
				t.Fatal(err)
			}
			stage := "start"
			if mode == "fit" {
				stage = "fit"
				enableSyntheticFit(t, f)
			}
			_, err = f.n1DB.Exec(`CREATE TRIGGER synthetic_capacity_barrier BEFORE INSERT ON execution_events WHEN NEW.event_type='stage' AND json_extract(NEW.payload_json,'$.stage')='` + stage + `' BEGIN SELECT synthetic_resource_barrier(); END`)
			if err != nil {
				t.Fatal(err)
			}
			engine := mode
			if mode == "fit" {
				engine = "llama_cpp"
			}
			req := capacityEvaluation(f, a, engine)
			if mode == "fit" {
				req["fit"] = map[string]any{"gpu_free_margin_mib": 128}
			}
			run := n1Call(t, f, "POST", "evaluation-runs", req, 202)
			id := run["run_id"].(string)
			if mode != "fit" {
				dispatchCapacityAttempt(t, f, id)
			}
			frozen := n1Wait(t, f, "evaluation-runs/"+id, func(v map[string]any) bool { return v["frozen_at"] != nil })
			if !barrier.Load() || frozen["state"] != "failed" || frozen["cleanup_state"] != "released" {
				t.Fatal("pre-spawn barrier or terminal failed", frozen)
			}
			encoded, _ := json.Marshal(frozen)
			if !strings.Contains(string(encoded), "required_capacity_unknown_or_insufficient") {
				t.Fatal("missing capacity failure", frozen)
			}
			assertCapacityZeroSpawn(t, f)
			// Explicit configuration-only restoration stays available with unknown resources.
			n1Call(t, f, "POST", "evaluation-runs/"+id+"/restore", n1Envelope(f, "restore-unknown"), 200)
			if !reflect.DeepEqual(before, f.instance.N1Configuration()) {
				t.Fatal("original config not restored")
			}
			assertCapacityZeroSpawn(t, f)
		})
	}
}
