package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/config"
	"llamactl/pkg/instance"
)

func TestModelDockStrataOwnerPauseAndOldRequests(t *testing.T) {
	f := strataFixture(t, "")
	before := f.instance.ControlSnapshot()
	op := dockOperation(t, f, "apply", "strata", "succeeded")
	for _, mode := range []string{"boot", "revision"} {
		request := n1Envelope(f, "stale-"+mode)
		request["action"] = "apply"
		request["engine"] = "llama_cpp"
		request["model"] = "alpha"
		request["patch"] = map[string]any{"context": 4096}
		if mode == "boot" {
			request["boot_id"] = "obsolete-boot"
		} else {
			request["expected_revision"] = before.Revision
		}
		code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/operations", request)
		if code < 400 {
			t.Fatalf("old %s admitted: %d %s", mode, code, b)
		}
	}
	policy := f.cfg.ResourcePolicy.Snapshot()
	code, b := f.call(t, "synthetic-management-key", "PUT", "/api/v1/resource-policy", map[string]any{"allow_ai": false, "boot_id": policy.BootID, "expected_revision": policy.Revision})
	if code != 200 {
		t.Fatalf("pause: %d %s", code, b)
	}
	deadline := time.Now().Add(8 * time.Second)
	for f.instance.IsRunning() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if f.instance.IsRunning() || f.instance.ControlSnapshot().ReadyToken != "" {
		t.Fatal("pause retained Strata owner/token", op.ID)
	}
	request := n1Envelope(f, "paused-apply")
	request["action"] = "apply"
	request["engine"] = "strata"
	request["model"] = "alpha"
	code, b = f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/operations", request)
	if code < 400 {
		t.Fatalf("paused load admitted: %d %s", code, b)
	}
	policy = f.cfg.ResourcePolicy.Snapshot()
	if _, err := f.cfg.ResourcePolicy.Update(true, policy.BootID, policy.Revision); err != nil {
		t.Fatal(err)
	}
	if f.instance.IsRunning() || f.instance.ControlSnapshot().ReadyToken != "" {
		t.Fatal("resume implicitly loaded")
	}
}

func TestModelDockRejectsIndependentSecondForegroundOwner(t *testing.T) {
	f := strataFixture(t, "")
	dockOperation(t, f, "apply", "strata", "succeeded")
	opts, err := f.instance.GetOptions().Clone()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	opts.BackendOptions.SetPort(port)
	// A separately constructed product owner shares the node's admission domain.
	second := instance.New("second", f.cfg, opts, nil)
	s := second.ControlSnapshot()
	recovery, err := second.BeginControl(s.BootID, s.Revision, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = recovery.VerifyRecovery(context.Background()); err != nil {
		recovery.Close()
		t.Fatal(err)
	}
	recovery.FinishControl("stopped", "")
	recovery.Close()
	s = second.ControlSnapshot()
	lease, err := second.BeginControl(s.BootID, s.Revision, true, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = lease.StartControl(ctx)
	lease.Close()
	if err == nil || !strings.Contains(err.Error(), "engine_owner_conflict") {
		t.Fatalf("second owner: %v", err)
	}
	if second.IsRunning() || !f.instance.IsRunning() {
		t.Fatal("second owner disturbed original ownership")
	}
	dockOperation(t, f, "stop", "", "succeeded")
}

func TestModelDockLLMFitDisconnectQueriesDurableOutcome(t *testing.T) {
	f := strataFixture(t, "")
	marker := filepath.Join(t.TempDir(), "synthetic-invocations")
	exe := filepath.Join(t.TempDir(), "synthetic-llmfit")
	script := fmt.Sprintf("#!/usr/bin/env python3\nimport sys,time\nif '--version' in sys.argv: print('llmfit 1.1.20');sys.exit(0)\nwith open(%q,'a') as f: f.write('called\\n')\ntime.sleep(30)\n", marker)
	if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	f.cfg.N1.LLMFit = config.LLMFitConfig{Command: exe, SHA256: syntheticDigest(t, exe)}
	envelope := n1Envelope(f, "disconnect-estimator")
	data, _ := json.Marshal(envelope)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", f.front.URL+"/api/v1/instances/router/llmfit", strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer synthetic-management-key")
	resp, err := f.front.Client().Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil {
		t.Fatal("synthetic disconnect did not interrupt client")
	}
	query := url.Values{"key": {"disconnect-estimator"}, "accepted_boot": {envelope["boot_id"].(string)}}
	result := n1Wait(t, f, "service-uses?"+query.Encode(), func(v map[string]any) bool { return v["frozen_at"] != nil })
	if result["cleanup_state"] != "released" || result["state"] != "failed" {
		t.Fatal(result)
	}
	// Reconnect queries and accepted byte-identical retries read the durable result.
	code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/llmfit", envelope)
	if code != 200 || !strings.Contains(string(b), result["run_id"].(string)) {
		t.Fatal("disconnect lost accepted identity")
	}
	calls, err := os.ReadFile(marker)
	if err != nil || string(calls) != "called\n" {
		t.Fatalf("estimator replayed: %q %v", calls, err)
	}
}

func TestModelDockStrataEvaluationCancelAndOwnerPriority(t *testing.T) {
	for _, mode := range []string{"cancel", "owner_pause"} {
		t.Run(mode, func(t *testing.T) {
			f := strataFixture(t, "slow_load")
			a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
			pin := *f.instance.GetOptions().Control.Models["alpha"].Strata
			f.cfg.N1.StrataModels = map[string]config.StrataModel{a["manifest_digest"].(string): pin}
			registration := n1Envelope(f, "pin-before-tune")
			registration["artifact_id"] = a["artifact_id"]
			n1Call(t, f, "POST", "inventory/register", registration, 200)
			req := n1Envelope(f, "serialized-cancel")
			req["candidates"] = []any{map[string]any{"candidate_id": "one", "engine": "strata", "artifact_id": a["artifact_id"], "artifact_manifest_digest": a["manifest_digest"], "deployment": map[string]any{"context": 4096}, "request": map[string]any{"template_version": "synthetic-v1", "parameters": map[string]any{"max_tokens": 8}}}}
			req["wall_seconds"], req["attempt_seconds"], req["cleanup_seconds"] = 60, 20, 5
			req["budget"] = map[string]any{"requests": 1, "tokens": 8, "bytes": 65536}
			req["notice_ref"], req["not_before"] = "SYNTHETIC", time.Now().Add(-time.Second).UnixMilli()
			req["fixture_version"], req["purpose"], req["parameter_ranges"] = "synthetic-v1", "synthetic_only", map[string]any{"context": []int{4096, 4096}}
			run := n1Call(t, f, "POST", "evaluation-runs", req, 202)
			id := run["run_id"].(string)
			attempt := n1Envelope(f, "slow-attempt")
			attempt["seq"], attempt["candidate_id"], attempt["fixture_id"] = 1, "one", "SYNTHETIC"
			attempt["messages"] = []map[string]string{{"role": "user", "content": "SYNTHETIC"}}
			messages, _ := json.Marshal(attempt["messages"])
			attempt["fixture_digest"] = fmt.Sprintf("%x", sha256.Sum256(messages))
			n1Call(t, f, "POST", "evaluation-runs/"+id+"/attempts", attempt, 202)
			deadline := time.Now().Add(4 * time.Second)
			for !f.instance.IsRunning() && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if !f.instance.IsRunning() {
				t.Fatal("slow-load owned process never started")
			}
			if mode == "cancel" {
				n1Call(t, f, "POST", "evaluation-runs/"+id+"/cancel", n1Envelope(f, "cancel-run"), 200)
			} else {
				s := f.cfg.ResourcePolicy.Snapshot()
				if _, err := f.cfg.ResourcePolicy.Update(false, s.BootID, s.Revision); err != nil {
					t.Fatal(err)
				}
			}
			frozen := n1Wait(t, f, "evaluation-runs/"+id, func(v map[string]any) bool { return v["frozen_at"] != nil })
			if frozen["cleanup_state"] != "released" || f.instance.IsRunning() || f.instance.ControlSnapshot().ReadyToken != "" {
				t.Fatal("cancel/pause retained Strata owner", frozen)
			}
			if frozen["state"] != "cancelled" {
				t.Fatal("cancel/pause wrong terminal state", frozen["state"])
			}
			again := n1Call(t, f, "GET", "evaluation-runs/"+id, nil, 200)
			if again["run_id"] != id || again["frozen_at"] != frozen["frozen_at"] {
				t.Fatal("reconnect replayed evaluation")
			}
		})
	}
}

func TestModelDockNativeUnloadFailureStillStopsOwnedTree(t *testing.T) {
	for _, mode := range []string{"unload_error", "unload_slow"} {
		t.Run(mode, func(t *testing.T) {
			f := newN1FixtureWith(t, func(_ *config.AppConfig, opts *instance.Options) {
				opts.Environment["P3_SYNTHETIC_MODE"] = mode
			})
			req, _ := n1PreparedEvaluation(t, f)
			run := n1Call(t, f, "POST", "evaluation-runs", req, 202)
			id := run["run_id"].(string)
			attempt := n1Envelope(f, "unload-failure-attempt")
			attempt["seq"], attempt["candidate_id"], attempt["fixture_id"] = 1, "one", "SYNTHETIC"
			attempt["messages"] = []map[string]string{{"role": "user", "content": "SYNTHETIC"}}
			messages, _ := json.Marshal(attempt["messages"])
			attempt["fixture_digest"] = fmt.Sprintf("%x", sha256.Sum256(messages))
			n1Call(t, f, "POST", "evaluation-runs/"+id+"/attempts", attempt, 202)
			result := n1Wait(t, f, "evaluation-runs/"+id+"/attempts/1", func(v map[string]any) bool { return v["receipt"] != nil })
			if result["receipt"].(map[string]any)["cleanup_state"] != "released" || f.instance.IsRunning() {
				t.Fatal("unload failure abandoned owned process", result)
			}
			n1Call(t, f, "POST", "evaluation-runs/"+id+"/finish", n1Envelope(f, "finish-unload-failure"), 200)
			finished := n1Wait(t, f, "evaluation-runs/"+id, func(v map[string]any) bool { return v["frozen_at"] != nil })
			found := false
			for _, event := range finished["events"].([]any) {
				if event.(map[string]any)["event_type"] == "cleanup_warning" {
					found = true
				}
			}
			if !found || finished["cleanup_state"] != "released" {
				t.Fatal("missing durable cleanup warning/release evidence", finished)
			}
		})
	}
}

func TestModelDockLLMFitFiniteFailureAndReadback(t *testing.T) {
	for _, mode := range []string{"version", "overflow", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			f := strataFixture(t, "")
			f.front.Client().Timeout = 25 * time.Second
			script := "#!/usr/bin/env python3\nimport sys,time\n"
			if mode == "version" {
				script += "print('llmfit unsupported')\n"
			} else {
				script += "if '--version' in sys.argv: print('llmfit 1.1.20'); sys.exit(0)\n"
				if mode == "overflow" {
					script += "sys.stdout.write('x'*131072);sys.stdout.flush();time.sleep(30)\n"
				} else {
					script += "time.sleep(30)\n"
				}
			}
			exe := filepath.Join(t.TempDir(), "synthetic-llmfit")
			if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			f.cfg.N1.LLMFit = config.LLMFitConfig{Command: exe, SHA256: syntheticDigest(t, exe)}
			req := n1Envelope(f, "llmfit-failure")
			code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/llmfit", req)
			if code != 200 {
				t.Fatalf("failure: %d %s", code, b)
			}
			var result map[string]any
			json.Unmarshal(b, &result)
			if result["state"] != "failed" || result["cleanup_state"] != "released" {
				t.Fatal(result)
			}
			code, b = f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/llmfit", req)
			if code != 200 || !strings.Contains(string(b), fmt.Sprint(result["run_id"])) {
				t.Fatal("lost durable failure readback")
			}
			if f.instance.IsRunning() {
				t.Fatal("estimator left running engine")
			}
		})
	}
}
