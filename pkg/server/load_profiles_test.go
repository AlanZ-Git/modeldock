package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"llamactl/pkg/config"
	"llamactl/pkg/database"
	"llamactl/pkg/instance"
	"llamactl/pkg/manager"
	"llamactl/pkg/resources"
)

const fixtureGPUUUID = "GPU-00000000-0000-0000-0000-000000000002"

func loadFixture(t *testing.T) (*deploymentFixture, string) {
	t.Helper()
	capture := filepath.Join(t.TempDir(), "requests.jsonl")
	python, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal(e)
	}
	python, _ = filepath.Abs(python)
	script, _ := filepath.Abs("../../tools/synthetic/engine.py")
	collect := func(ctx context.Context) resources.Reading {
		r := syntheticN1Resources(ctx)
		r.GPU.Devices[0].Index = 2
		r.GPU.Devices[0].UUID = fixtureGPUUUID
		r.GPU.Devices[0].Name = "SYNTHETIC public GPU"
		r.GPU.Devices[0].MemoryUsed = r.GPU.Devices[0].MemoryFree
		return r
	}
	f := newN1FixtureWith(t, func(cfg *config.AppConfig, opts *instance.Options) {
		cfg.GPU.DeviceUUIDs = []string{fixtureGPUUUID}
		cfg.ConfigPath = filepath.Join(cfg.DataDir, "software.yaml")
		if e := os.WriteFile(cfg.ConfigPath, []byte("load_profiles:\n  admin_pin: \"0042\"\n"), 0600); e != nil {
			t.Fatal(e)
		}
		native := filepath.Join(t.TempDir(), "synthetic-native")
		data, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(native, data, 0700); err != nil {
			t.Fatal(err)
		}
		cfg.Backends.LlamaCpp.Command = native
		opts.Environment["MODELDOCK_SYNTHETIC_CAPTURE"] = capture
		opts.Environment["MODELDOCK_SYNTHETIC_MODE"] = "slow_inference"
		cfg.Backends.Custom = map[string]config.BackendSettings{"strata": {Command: python, SHA256: syntheticDigest(t, python), Args: []string{script}, Environment: map[string]string{"MODELDOCK_SYNTHETIC_CAPTURE": capture, "MODELDOCK_SYNTHETIC_MODE": "slow_inference", "CUDA_VISIBLE_DEVICES": "WRONG-OVERRIDDEN"}}}
	}, collect)
	t.Setenv("CUDA_VISIBLE_DEVICES", "AMBIENT-MUST-NOT-WIN")
	return f, capture
}
func lpCall(t *testing.T, f *deploymentFixture, method, path string, body any, want int) map[string]any {
	t.Helper()
	status, b := f.call(t, "synthetic-management-key", method, "/api/v1/instances/router/"+path, body)
	if status != want {
		t.Fatalf("%s %s: %d want %d: %s", method, path, status, want, b)
	}
	var out map[string]any
	if json.Unmarshal(b, &out) != nil {
		t.Fatalf("not JSON: %s", b)
	}
	return out
}
func lpBody(a map[string]any, name, engine string) map[string]any {
	return map[string]any{"name": name, "engine": engine, "artifact_id": a["artifact_id"], "artifact_manifest_digest": a["manifest_digest"], "parameters": map[string]any{"context": 4096}}
}
func lpSave(t *testing.T, f *deploymentFixture, a map[string]any, name, engine string) map[string]any {
	return lpCall(t, f, "POST", "load-profiles", lpBody(a, name, engine), 201)
}
func lpWait(t *testing.T, f *deploymentFixture, id string, ready bool) map[string]any {
	t.Helper()
	until := time.Now().Add(15 * time.Second)
	var out map[string]any
	for time.Now().Before(until) {
		out = lpCall(t, f, "GET", "service-uses/"+id, nil, 200)
		if ready && out["ready_token"] != "" && out["ready_token"] != nil {
			return out
		}
		if !ready && out["frozen_at"] != nil {
			if out["cleanup_state"] != "released" {
				t.Fatalf("cleanup not released: %+v", out)
			}
			return out
		}
		if ready && out["frozen_at"] != nil {
			t.Fatalf("use failed before ready: %+v", out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("use timeout %+v", out)
	return nil
}
func lpRestart(t *testing.T, f *deploymentFixture) {
	t.Helper()
	f.front.Close()
	f.manager.Shutdown()
	var seq int
	var dbName, path string
	if err := f.n1DB.QueryRow("PRAGMA database_list").Scan(&seq, &dbName, &path); err != nil {
		t.Fatal(err)
	}
	db, e := database.Open(&database.Config{Path: path})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	collect := func(ctx context.Context) resources.Reading {
		r := syntheticN1Resources(ctx)
		r.GPU.Devices[0].Index = 2
		r.GPU.Devices[0].UUID = fixtureGPUUUID
		return r
	}
	im := manager.NewWithResourceCollector(f.cfg, db, collect)
	t.Cleanup(im.Shutdown)
	f.manager = im
	f.n1DB = db.DB
	f.n1Store = db.N1Store()
	f.instance, e = im.GetInstance("router")
	if e != nil {
		t.Fatal(e)
	}
	s := f.instance.ControlSnapshot()
	if _, e = im.(manager.ControlManager).RecoverControl(context.Background(), "router", s.BootID, s.Revision); e != nil {
		t.Fatal(e)
	}
	f.front = httptest.NewServer(SetupRouter(NewHandler(im, nil, *f.cfg, db, nil)))
	t.Cleanup(f.front.Close)
}
func lpRequest(f *deploymentFixture, use map[string]any, body string) (int, []byte, error) {
	req, _ := http.NewRequest("POST", f.front.URL+"/api/v1/instances/router/proxy/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer synthetic-management-key")
	req.Header.Set("X-Service-Use", use["use_id"].(string))
	req.Header.Set("X-Ready-Token", use["ready_token"].(string))
	resp, e := f.front.Client().Do(req)
	if e != nil {
		return 0, nil, e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(resp.Body)
	return resp.StatusCode, b, e
}
func lpInstallStrata(t *testing.T, f *deploymentFixture, a map[string]any) {
	t.Helper()
	// Independent native Strata pin is administrator-installed, never fabricated
	// from a llama.cpp parameter or supplied via the new profile API.
	python, _ := exec.LookPath("python3")
	python, _ = filepath.Abs(python)
	path := filepath.Join(f.cfg.DataDir, "approved-strata.json")
	b, _ := json.Marshal(map[string]any{"exe": python, "args": []string{"--model", filepath.Join(f.cfg.N1.Roots["fixture"], "synthetic.gguf")}, "model_name": "SYNTHETIC-approved", "backend": "cuda"})
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	f.cfg.N1.StrataModels = map[string]config.StrataModel{a["manifest_digest"].(string): {Config: path, ConfigSHA256: syntheticDigest(t, path), EngineSHA256: syntheticDigest(t, python), ModelName: "SYNTHETIC-approved", EngineVersion: "SYNTHETIC-strata-engine-v1"}}
}

func TestLoadProfilesHTTPCompleteDualEngine(t *testing.T) {
	f, capture := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	neighbor := lpSave(t, f, a, "neighbor", "llama_cpp")
	for _, engine := range []string{"llama_cpp", "strata"} {
		p := lpSave(t, f, a, "daily-"+engine, engine)
		id := p["profile_id"].(string)
		duplicate := lpBody(a, "daily-"+engine, engine)
		lpCall(t, f, "POST", "load-profiles", duplicate, 409)
		wrong := lpBody(a, "bad-cross-"+engine, engine)
		if engine == "strata" {
			wrong["parameters"] = map[string]any{"gpu_layers": 1}
		} else {
			wrong["parameters"] = map[string]any{"kv_grow": true}
		}
		lpCall(t, f, "POST", "load-profiles", wrong, 422)
		lpCall(t, f, "GET", "load-profiles?name="+url.QueryEscape("daily-"+engine), nil, 200)
		update := lpBody(a, "daily-"+engine, engine)
		update["expected_version"] = 1
		update["parameters"] = map[string]any{"context": 8192}
		p = lpCall(t, f, "PUT", "load-profiles/"+id, update, 200)
		if p["version"] != float64(2) {
			t.Fatal(p)
		}
		lpCall(t, f, "PUT", "load-profiles/"+id, update, 409)
		p = lpCall(t, f, "POST", "load-profiles/"+id+"/restore", map[string]any{"expected_version": 2, "restore_version": 1}, 200)
		if p["version"] != float64(3) {
			t.Fatal(p)
		}
		lpRestart(t, f)
		p = lpCall(t, f, "GET", "load-profiles/"+id, nil, 200)
		if p["version"] != float64(3) {
			t.Fatal("restart lost version", p)
		}
		req := n1Envelope(f, "load-"+engine)
		req["profile_name"] = "daily-" + engine
		accepted := lpCall(t, f, "POST", "load-profiles/use", req, 202)
		run := accepted["run_id"].(string)
		use := lpWait(t, f, run, true)
		if use["request_contract"] != nil || use["prompt_digest"] != nil || use["generation_source"] != "caller_per_request" {
			t.Fatal("test contract leaked to daily use", use)
		}
		// Actual child receives configured UUID even with contradictory ambient/backend
		// environment. Public diagnostics resolve physical smi index 2, not ordinal 0.
		code, raw := f.call(t, "synthetic-management-key", "GET", "/api/v1/manager", nil)
		if code != 200 || !strings.Contains(string(raw), fixtureGPUUUID) || !strings.Contains(string(raw), `"index":2`) {
			t.Fatalf("GPU diagnostics %d %s", code, raw)
		}
		body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"SYNTHETIC caller custom prompt %s"}],"max_tokens":777,"temperature":0.7}`, use["model"], engine)
		result := make(chan error, 1)
		go func() {
			code, b, e := lpRequest(f, use, body)
			if e == nil && code != 200 {
				e = fmt.Errorf("inference %d %s", code, b)
			}
			result <- e
		}()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			v := lpCall(t, f, "GET", "service-uses/"+run, nil, 200)
			if v["active_requests"] == float64(1) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		lpCall(t, f, "DELETE", "load-profiles/"+id, map[string]any{"admin_pin": "0042"}, 200)
		lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
		lpCall(t, f, "POST", "load-profiles/"+id+"/use", n1Envelope(f, "new-deleted-use"), 404)
		if e := <-result; e != nil {
			t.Fatal("accepted inference did not survive deletion", e)
		}
		// A second caller request with NO max_tokens proves no 128/default contract is
		// injected and that deleting the config did not invalidate its frozen lease.
		code, raw, e := lpRequest(f, use, fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"SYNTHETIC no generation defaults"}]}`, use["model"]))
		if e != nil || code != 200 {
			t.Fatalf("frozen use %d %s %v", code, raw, e)
		}
		lpCall(t, f, "POST", "service-uses/"+run+"/release", n1Envelope(f, "release-"+engine), 200)
		finished := lpWait(t, f, run, false)
		events := finished["events"].([]any)
		loadFound, inferFound := false, false
		for _, event := range events {
			v := event.(map[string]any)
			if v["event_type"] == "resources" {
				payload := v["payload"].(map[string]any)
				phase := payload["phase"]
				coverage := payload["coverage"].(map[string]any)
				if phase == "load" || phase == "inference" {
					if coverage["distinct_snapshots"].(float64) < 2 || coverage["sample_class"] != "quick_smoke" || coverage["margin_conclusion"] != "unknown_not_a_capacity_guarantee" {
						t.Fatalf("incomplete sample truth %+v", coverage)
					}
					for k := range coverage["metrics"].(map[string]any) {
						if strings.HasPrefix(k, "device.0.") {
							t.Fatal("sampled unrelated ordinal 0", coverage)
						}
					}
					loadFound = loadFound || phase == "load"
					inferFound = inferFound || phase == "inference"
				}
			}
		}
		if !loadFound || !inferFound {
			t.Fatal("missing load/inference samples")
		}
		lpRestart(t, f)
		lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
		lpCall(t, f, "GET", "service-uses/"+run, nil, 200)
	}
	data, e := os.ReadFile(capture)
	if e != nil {
		t.Fatal(e)
	}
	var custom, noDefault, spawns int
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var v map[string]any
		if json.Unmarshal([]byte(line), &v) != nil {
			t.Fatal(line)
		}
		if v["stage"] == "spawn" {
			spawns++
			if v["cuda_visible_devices"] != fixtureGPUUUID {
				t.Fatal("spawn mapping ignored", v)
			}
		} else {
			r := v["request"].(map[string]any)
			if r["max_tokens"] == float64(777) {
				custom++
			}
			if r["max_tokens"] == nil {
				noDefault++
			}
		}
	}
	if custom != 2 || noDefault != 2 || spawns != 2 {
		t.Fatalf("caller fields not forwarded %d %d %d", custom, noDefault, spawns)
	}
	lpCall(t, f, "GET", "load-profiles/"+neighbor["profile_id"].(string), nil, 200)
	if _, e = os.Stat(filepath.Join(f.cfg.N1.Roots["fixture"], "synthetic.gguf")); e != nil {
		t.Fatal("model changed", e)
	}
}
func TestLoadProfilesPINManualUnlinkAndConcurrencyHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	p := lpSave(t, f, a, "delete-target", "llama_cpp")
	id := p["profile_id"].(string)
	path := "load-profiles/" + id
	for _, body := range []any{nil, map[string]any{}, map[string]any{"admin_pin": 42}, map[string]any{"admin_pin": "42"}, map[string]any{"admin_pin": "００４２"}, map[string]any{"admin_pin": "0043"}, map[string]any{"admin_pin": "0042", "unexpected": true}} {
		lpCall(t, f, "DELETE", path, body, 403)
		lpCall(t, f, "GET", path, nil, 200)
	}
	setPIN := func(value string) {
		t.Helper()
		if e := os.WriteFile(f.cfg.ConfigPath, []byte("load_profiles:\n  admin_pin: "+value+"\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	setPIN(`""`)
	lpCall(t, f, "DELETE", path, map[string]any{"admin_pin": "0042"}, 403)
	setPIN(`1234`)
	lpCall(t, f, "DELETE", path, map[string]any{"admin_pin": "1234"}, 403)
	setPIN(`"0017"`)
	lpCall(t, f, "DELETE", path, map[string]any{"admin_pin": "0042"}, 403)
	lpCall(t, f, "DELETE", path, map[string]any{"admin_pin": "0017"}, 200)
	// Preserve a durable synthetic measurement receipt byte-for-byte, even across
	// manual single-file removal and restart. No old fit/trial is re-executed.
	before := n1Envelope(f, "history-neighbor")
	_ = before
	history := database.ExecutionRun{ID: strings.Repeat("a", 64), Kind: "evaluation", Scope: "synthetic-history", Instance: "router", Boot: f.instance.ControlSnapshot().BootID, Key: "fixture-history", Payload: json.RawMessage(`{}`), Manifest: json.RawMessage(`{"synthetic":true}`), Deadline: time.Now().Add(time.Minute).UnixMilli(), Budget: database.RunBudget{Requests: 1, Tokens: 1, Bytes: 1}}
	if _, _, e := f.n1Store.Accept(context.Background(), history); e != nil {
		t.Fatal(e)
	}
	if _, e := f.n1Store.Append(context.Background(), history.ID, "resources", "", json.RawMessage(`{"fixture":"SYNTHETIC-preserved-measurement"}`)); e != nil {
		t.Fatal(e)
	}
	if e := f.n1Store.Freeze(context.Background(), history.ID, "succeeded", "released", json.RawMessage(`{}`)); e != nil {
		t.Fatal(e)
	}
	original, e := f.n1Store.Events(context.Background(), history.ID)
	if e != nil {
		t.Fatal(e)
	}
	p = lpSave(t, f, a, "manual-target", "llama_cpp")
	id = p["profile_id"].(string)
	manual := filepath.Join(f.cfg.DataDir, "load-profiles", id+".json")
	if e = os.Remove(manual); e != nil {
		t.Fatal(e)
	}
	lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
	lpCall(t, f, "POST", "load-profiles/"+id+"/use", n1Envelope(f, "unlinked-use"), 404)
	update := lpBody(a, "manual-target", "llama_cpp")
	update["expected_version"] = 1
	lpCall(t, f, "PUT", "load-profiles/"+id, update, 404)
	lpRestart(t, f)
	listed := lpCall(t, f, "GET", "load-profiles", nil, 200)
	if len(listed["profiles"].([]any)) != 0 {
		t.Fatal("manual unlink resurrected", listed)
	}
	after, e := f.n1Store.Events(context.Background(), history.ID)
	if e != nil {
		t.Fatal(e)
	}
	x, _ := json.Marshal(original)
	y, _ := json.Marshal(after)
	if string(x) != string(y) {
		t.Fatal("measurement history changed")
	}
	// API update/delete/use share a lock through acceptance. Winning use is frozen;
	// winning delete makes update/use fail, and no late writer recreates the file.
	p = lpSave(t, f, a, "concurrent", "llama_cpp")
	id = p["profile_id"].(string)
	update = lpBody(a, "concurrent", "llama_cpp")
	update["expected_version"] = 1
	var wg sync.WaitGroup
	results := make(chan int, 3)
	for _, op := range []struct {
		method, suffix string
		body           any
	}{{"PUT", "", update}, {"DELETE", "", map[string]any{"admin_pin": "0017"}}, {"POST", "/use", n1Envelope(f, "racing-use")}} {
		wg.Add(1)
		go func(method, suffix string, body any) {
			defer wg.Done()
			status, _ := f.call(t, "synthetic-management-key", method, "/api/v1/instances/router/load-profiles/"+id+suffix, body)
			results <- status
		}(op.method, op.suffix, op.body)
	}
	wg.Wait()
	close(results)
	for status := range results {
		if status != 200 && status != 202 && status != 404 {
			t.Fatal("incoherent race status", status)
		}
	}
	lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
	lpRestart(t, f)
	lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
}
