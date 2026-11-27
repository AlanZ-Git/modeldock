package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"llamactl/pkg/database"
	"os"
	"testing"
	"time"
)

func n1MessageDigest(v any) string { b, _ := json.Marshal(v); return database.N1Digest(b) }
func enableSyntheticFit(t *testing.T, f *deploymentFixture) {
	t.Helper()
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.N1.FitCommand = os.Args[0]
	f.cfg.N1.FitSHA256 = fmt.Sprintf("%x", sha256.Sum256(b))
}
func fitRequest(f *deploymentFixture, a map[string]any, key string) map[string]any {
	req := n1Envelope(f, key)
	req["candidates"] = []any{map[string]any{"candidate_id": "one", "artifact_id": a["artifact_id"], "artifact_manifest_digest": a["manifest_digest"], "deployment": map[string]any{"context": 2048, "gpu_layers": 0}, "request": map[string]any{"template_version": "synthetic-v1", "parameters": map[string]any{"max_tokens": 8}}}}
	req["wall_seconds"], req["attempt_seconds"], req["cleanup_seconds"] = 30, 20, 5
	req["budget"] = map[string]any{"requests": 1, "tokens": 8, "bytes": 65536}
	req["notice_ref"], req["not_before"] = "synthetic-only-notice", time.Now().Add(-time.Second).UnixMilli()
	req["fixture_version"], req["purpose"] = "synthetic-v1", "synthetic_only"
	req["parameter_ranges"] = map[string]any{"context": []int{2048, 2048}, "gpu_layers": []int{0, 0}}
	req["fit"] = map[string]any{"gpu_free_margin_mib": 128}
	return req
}
func fitEvent(t *testing.T, run map[string]any) map[string]any {
	t.Helper()
	for _, e := range run["events"].([]any) {
		ev := e.(map[string]any)
		if ev["event_type"] == "fit_suggestion" {
			return ev["payload"].(map[string]any)
		}
	}
	t.Fatal("missing fit event", run)
	return nil
}
func TestN1FitHTTPAndExplicitRestore(t *testing.T) {
	t.Setenv("N1_SYNTHETIC_FIT_MODE", "auto-layers")
	f := newN1Fixture(t)
	cap := n1Call(t, f, "GET", "fit", nil, 200)
	if cap["available"] != false || cap["reason"] != "fit_not_configured" || f.instance.IsRunning() {
		t.Fatal(cap)
	}
	a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
	req := fitRequest(f, a, "unsupported-fit")
	n1Call(t, f, "POST", "evaluation-runs", req, 409)
	enableSyntheticFit(t, f)
	cap = n1Call(t, f, "GET", "fit", nil, 200)
	if cap["available"] != true {
		t.Fatal(cap)
	}
	before := f.instance.N1Configuration()
	req = fitRequest(f, a, "fit-ok")
	run := n1Call(t, f, "POST", "evaluation-runs", req, 202)
	id := run["run_id"].(string)
	run = n1Wait(t, f, "evaluation-runs/"+id, func(v map[string]any) bool { return v["frozen_at"] != nil })
	result := fitEvent(t, run)
	suggested := result["deployment"].(map[string]any)
	if run["state"] != "succeeded" || result["proof"] != "estimate_only" || suggested["context"] != float64(2048) || suggested["gpu_layers"] != float64(999) {
		t.Fatal(run)
	}
	if f.count("/models/load") != 0 || f.instance.IsRunning() {
		t.Fatal("estimate loaded model")
	}
	replay := n1Call(t, f, "POST", "evaluation-runs", req, 202)
	if replay["run_id"] != id {
		t.Fatal("fit replay changed run")
	}
	// A measured candidate uses the same actual preset context, not fit's estimate.
	measured := fitRequest(f, a, "measure-context")
	measured["candidates"].([]any)[0].(map[string]any)["deployment"] = suggested
	measured["parameter_ranges"] = map[string]any{"context": []int{2048, 2048}, "gpu_layers": []int{999, 999}}
	delete(measured, "fit")
	run2 := n1Call(t, f, "POST", "evaluation-runs", measured, 202)
	id2 := run2["run_id"].(string)
	attempt := n1Envelope(f, "measure-attempt")
	attempt["seq"], attempt["candidate_id"], attempt["fixture_id"] = 1, "one", "synthetic"
	attempt["messages"] = []map[string]string{{"role": "user", "content": "synthetic"}}
	// Canonical digest from the normal N1 message contract.
	attempt["fixture_digest"] = n1MessageDigest(attempt["messages"])
	n1Call(t, f, "POST", "evaluation-runs/"+id2+"/attempts", attempt, 202)
	delivery := n1Wait(t, f, "evaluation-runs/"+id2+"/attempts/1", func(v map[string]any) bool { return v["receipt"] != nil })
	proof := delivery["receipt"].(map[string]any)["context_proof"].(map[string]any)
	if proof["actual_context"] != float64(2048) || proof["load_verified"] != true || proof["inference_verified"] != true || proof["target_length_verified"] != false {
		t.Fatal(proof)
	}
	n1Call(t, f, "POST", "evaluation-runs/"+id2+"/finish", n1Envelope(f, "finish"), 200)
	n1Wait(t, f, "evaluation-runs/"+id2, func(v map[string]any) bool { return v["frozen_at"] != nil })
	restore := n1Envelope(f, "restore-original")
	restored := n1Call(t, f, "POST", "evaluation-runs/"+id+"/restore", restore, 200)
	if restored["state"] != "succeeded" || f.instance.IsRunning() || f.instance.ControlSnapshot().ReadyToken != "" {
		t.Fatal(restored)
	}
	after := f.instance.N1Configuration()
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("config not restored: %+v %+v", before, after)
	}
	replay = n1Call(t, f, "POST", "evaluation-runs/"+id+"/restore", restore, 200)
	if replay["run_id"] != restored["run_id"] {
		t.Fatal("restore replay")
	}
	// Explicit restore never changes the owner policy, and cannot bypass a pause.
	policy := f.cfg.ResourcePolicy.Snapshot()
	if _, err := f.cfg.ResourcePolicy.Update(false, policy.BootID, policy.Revision); err != nil {
		t.Fatal(err)
	}
	n1Call(t, f, "POST", "evaluation-runs/"+id+"/restore", n1Envelope(f, "paused-restore"), 409)
	if f.cfg.ResourcePolicy.Snapshot().AllowAI {
		t.Fatal("restored paused owner")
	}
}
