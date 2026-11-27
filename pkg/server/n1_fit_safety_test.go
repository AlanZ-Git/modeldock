package server

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestN1FitFailuresRemainDurableAndSanitized(t *testing.T) {
	for _, mode := range []string{"failure", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			f := newN1Fixture(t)
			enableSyntheticFit(t, f)
			f.instance.GetOptions().Environment["N1_SYNTHETIC_FIT_MODE"] = mode
			a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
			r := n1Call(t, f, "POST", "evaluation-runs", fitRequest(f, a, "failed-fit"), 202)
			path := "evaluation-runs/" + r["run_id"].(string)
			r = n1Wait(t, f, path, func(v map[string]any) bool { return v["frozen_at"] != nil })
			event := fitEvent(t, r)
			if r["state"] != "failed" || r["cleanup_state"] != "released" || event["deployment"] != nil || event["error_code"] == "" {
				t.Fatal(r)
			}
			body, _ := json.Marshal(r)
			for _, secret := range []string{"private/path", "secret-backend-body", "unsafe", f.cfg.N1.FitCommand} {
				if bytes.Contains(body, []byte(secret)) {
					t.Fatal("raw backend output/path escaped into durable evidence")
				}
			}
			if f.instance.IsRunning() || f.count("/models/load") != 0 {
				t.Fatal("fit failure started model")
			}
			// Reconciliation returns the same failure; it must not execute fit again.
			r2 := n1Call(t, f, "GET", path, nil, 200)
			if r2["run_id"] != r["run_id"] || fitEvent(t, r2)["state"] != "failed" {
				t.Fatal(r2)
			}
		})
	}
}

func TestN1FitAdmissionCancellationAndOwner(t *testing.T) {
	for _, cause := range []string{"cancel", "owner_pause", "capability_revocation"} {
		t.Run(cause, func(t *testing.T) {
			f := newN1Fixture(t)
			enableSyntheticFit(t, f)
			f.instance.GetOptions().Environment["N1_SYNTHETIC_FIT_MODE"] = "wait"
			a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
			key, keyID := n1KeyShape(t, f, "fit-owner", []string{"evaluate"}, false)
			status, b := f.call(t, key, "POST", "/api/v1/instances/router/evaluation-runs", fitRequest(f, a, "waiting-fit"))
			if status != 202 {
				t.Fatalf("%d %s", status, b)
			}
			var r map[string]any
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
			path := "evaluation-runs/" + r["run_id"].(string)
			// The accepted fit owns the same global admission lane as measurements.
			n1Call(t, f, "POST", "evaluation-runs", fitRequest(f, a, "concurrent-fit"), 409)
			if cause == "owner_pause" {
				p := f.cfg.ResourcePolicy.Snapshot()
				if _, err := f.cfg.ResourcePolicy.Update(false, p.BootID, p.Revision); err != nil {
					t.Fatal(err)
				}
			} else if cause == "capability_revocation" {
				if err := f.n1Store.SetCapabilities(context.Background(), keyID, f.instance.ID, nil); err != nil {
					t.Fatal(err)
				}
			} else {
				n1Call(t, f, "POST", path+"/cancel", n1Envelope(f, "cancel-fit"), 200)
			}
			r = n1Wait(t, f, path, func(v map[string]any) bool { return v["frozen_at"] != nil })
			if r["state"] == "succeeded" || r["cleanup_state"] != "released" || f.instance.IsRunning() {
				t.Fatal(r)
			}
			if cause == "owner_pause" {
				if f.cfg.ResourcePolicy.Snapshot().AllowAI {
					t.Fatal("fit resumed owner")
				}
				n1Call(t, f, "POST", "evaluation-runs", fitRequest(f, a, "paused-new-fit"), 409)
			}
		})
	}
}

func TestN1FitStrictRemoteBoundaryAndRestoreScope(t *testing.T) {
	f := newN1Fixture(t)
	enableSyntheticFit(t, f)
	a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
	for _, field := range []string{"command", "model_path", "extra_args", "shell"} {
		req := fitRequest(f, a, "reject-"+field)
		req["fit"].(map[string]any)[field] = "untrusted"
		n1Call(t, f, "POST", "evaluation-runs", req, 422)
	}
	bad := fitRequest(f, a, "wrong-boot")
	bad["boot_id"] = "not-current-boot"
	n1Call(t, f, "POST", "evaluation-runs", bad, 409)
	bad = fitRequest(f, a, "wrong-revision")
	bad["expected_revision"] = 0
	n1Call(t, f, "POST", "evaluation-runs", bad, 409)
	f.cfg.N1.FitSHA256 = strings.Repeat("0", 64)
	cap := n1Call(t, f, "GET", "fit", nil, 200)
	if cap["available"] != false || cap["reason"] != "fit_binary_changed" {
		t.Fatal(cap)
	}
	n1Call(t, f, "POST", "evaluation-runs", fitRequest(f, a, "changed-binary"), 409)
	enableSyntheticFit(t, f)
	r := n1Call(t, f, "POST", "evaluation-runs", fitRequest(f, a, "restore-scope"), 202)
	path := "evaluation-runs/" + r["run_id"].(string)
	n1Wait(t, f, path, func(v map[string]any) bool { return v["frozen_at"] != nil })
	key, _ := n1KeyShape(t, f, "different-scope", []string{"evaluate"}, false)
	status, _ := f.call(t, key, "POST", "/api/v1/instances/router/"+path+"/restore", n1Envelope(f, "foreign-restore"))
	if status != 404 {
		t.Fatal("restored another scope", status)
	}
	bad = n1Envelope(f, "restore-stale")
	bad["expected_revision"] = 0
	n1Call(t, f, "POST", path+"/restore", bad, 409)
	bad = n1Envelope(f, "restore-injection")
	bad["configuration"] = map[string]any{"model_path": "not-allowed"}
	n1Call(t, f, "POST", path+"/restore", bad, 422)
	// Explicit current configuration restoration remains possible after failures.
	n1Call(t, f, "POST", path+"/restore", n1Envelope(f, "restore-valid"), 200)
}
