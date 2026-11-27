package instance

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// The child exits before the Go test flag parser sees native engine argv. It is
// a synthetic executable, not a shell or model; only this test sets its marker.
func init() {
	if mode := os.Getenv("LLAMACTL_CONTROLLED_TEST_CHILD"); strings.HasPrefix(mode, "advisory-") {
		if len(os.Args) == 2 && os.Args[1] == "--version" {
			switch mode {
			case "advisory-release":
				fmt.Println("version: 1.0.0-dev (build 12359, commit b1b770d90)")
			case "advisory-release-mismatch":
				fmt.Println("version: 1.1.0-dev (build 12360, commit deadbee)")
			case "advisory-mismatch":
				fmt.Println("version: 11717 (848bbda90)")
			case "advisory-unknown":
				fmt.Println("SYNTHETIC unrecognized version; runtime unknown")
			case "advisory-failure":
				os.Exit(2)
			}
			os.Exit(0)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if os.Getenv("LLAMACTL_CONTROLLED_TEST_CHILD") == "stdin-exit" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
}

// Actual owned synthetic child; no CUDA/model-quality claim.
func TestControlledVersionAdvisoryAllowsStart(t *testing.T) {
	for _, mode := range []string{"release", "release-mismatch", "mismatch", "unknown", "failure"} {
		t.Run(mode, func(t *testing.T) {
			cfg, opts := controlledFixture(t)
			cfg.Backends.LlamaCpp.Command = os.Args[0]
			opts.BackendOptions.SetPort(0)
			opts.Environment = map[string]string{"LLAMACTL_CONTROLLED_TEST_CHILD": "advisory-" + mode}
			inst, err := NewChecked("advisory", cfg, opts, nil)
			if err != nil {
				t.Fatal(err)
			}
			inst.ObserveConfiguredEngine(context.Background())
			observed := inst.ControlSnapshot().ObservedEngine
			want := "unknown"
			if mode == "mismatch" || mode == "release-mismatch" {
				want = "mismatch"
			} else if mode == "release" {
				want = "observed"
			}
			if mode == "release" && (observed.Build != "b12359" || observed.Commit != "b1b770d90") {
				t.Fatalf("reported identity changed: %+v", observed)
			}
			if observed.Status != want {
				t.Fatalf("observation: %+v", observed)
			}
			if err := inst.Start(); err != nil {
				t.Fatalf("version-only start refusal: %v", err)
			}
			t.Cleanup(func() {
				if inst.IsRunning() {
					_ = inst.Stop()
				}
			})
			if !inst.IsRunning() {
				t.Fatal("synthetic child not running")
			}
			if err := inst.Stop(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestControlledSyntheticLifecycle(t *testing.T) {
	cfg, opts := controlledFixture(t)
	cfg.Backends.LlamaCpp.Command = os.Args[0]
	opts.BackendOptions.SetPort(0)
	opts.Environment = map[string]string{"LLAMACTL_CONTROLLED_TEST_CHILD": "stdin-exit"}
	inst, err := NewChecked("synthetic-lifecycle", cfg, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := inst.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if inst.IsRunning() {
			_ = inst.Stop()
		}
	}()
	if !inst.IsRunning() {
		t.Fatal("synthetic child not running")
	}
	if inst.process.shouldAutoRestart() {
		t.Fatal("controlled auto-restart enabled")
	}
	if err := inst.Restart(); err != nil {
		t.Fatal(err)
	}
	if !inst.IsRunning() {
		t.Fatal("restart did not start synthetic child")
	}
	if err := inst.Stop(); err != nil {
		t.Fatal(err)
	}
	if inst.GetStatus() != Stopped {
		t.Fatal("synthetic child not stopped")
	}
	inst.process.mu.Lock()
	monitor := inst.process.monitorDone
	inst.process.mu.Unlock()
	if monitor != nil {
		t.Fatal("stop returned before generation cleanup")
	}
	candidate, _ := inst.GetOptions().Clone()
	candidate.BackendOptions.LlamaServerOptions.ModelsMax = 2
	if err := inst.SetOptions(candidate); err == nil {
		t.Fatal("invalid direct controlled options committed")
	}
	lease, err := inst.BeginMaintenance()
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Retire(); err != nil {
		t.Fatal(err)
	}
	if err := lease.Start(); err == nil {
		t.Fatal("retired lease can start")
	}
	lease.Close()
}
