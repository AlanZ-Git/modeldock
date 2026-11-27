package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/config"
	"llamactl/pkg/instance"
	"llamactl/pkg/manager"
	"llamactl/pkg/resources"
)

func syntheticDigest(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func strataFixture(t *testing.T, mode string, collectors ...func(context.Context) resources.Reading) *deploymentFixture {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("synthetic protocol fixtures require python3")
	}
	python, _ = filepath.Abs(python)
	script, _ := filepath.Abs("../../tools/synthetic/engine.py")
	return newN1FixtureWith(t, func(cfg *config.AppConfig, opts *instance.Options) {
		cfg.Backends.Custom = map[string]config.BackendSettings{"strata": {Command: python, SHA256: syntheticDigest(t, python), Args: []string{script}, Environment: map[string]string{"MODELDOCK_SYNTHETIC_MODE": mode, "CUDA_DEVICE_ORDER": "PCI_BUS_ID", "CUDA_VISIBLE_DEVICES": "0"}}}
		m := opts.Control.Models["alpha"]
		path := filepath.Join(t.TempDir(), "approved-strata.json")
		b, _ := json.Marshal(map[string]any{"exe": python, "args": []string{"--model", m.Path}, "model_name": "SYNTHETIC-approved", "backend": "cuda"})
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		m.Strata = &config.StrataModel{Config: path, ConfigSHA256: syntheticDigest(t, path), EngineSHA256: syntheticDigest(t, python), ModelName: "SYNTHETIC-approved", EngineVersion: "SYNTHETIC-strata-engine-v1"}
		opts.Control.Models["alpha"] = m
	}, collectors...)
}
func dockOperation(t *testing.T, f *deploymentFixture, action, engine string, want string) manager.ControlOperation {
	t.Helper()
	req := n1Envelope(f, fmt.Sprintf("dock-%d", time.Now().UnixNano()))
	req["action"] = action
	req["timeout_seconds"] = 5
	if action == "apply" {
		req["engine"], req["model"], req["patch"] = engine, "alpha", map[string]any{"context": 4096}
	}
	code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/operations", req)
	if code != 202 {
		t.Fatalf("submit: %d %s", code, b)
	}
	var op manager.ControlOperation
	_ = json.Unmarshal(b, &op)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		code, b = f.call(t, "synthetic-management-key", "GET", "/api/v1/instances/router/operations/"+op.ID, nil)
		if code != 200 {
			t.Fatalf("query: %d %s", code, b)
		}
		_ = json.Unmarshal(b, &op)
		if op.EndedAt != nil {
			if op.State != want {
				t.Fatalf("operation: %+v", op)
			}
			return op
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("synthetic operation deadline")
	return op
}
func TestModelDockBidirectionalOwnedSwitch(t *testing.T) {
	f := strataFixture(t, "")
	native := dockOperation(t, f, "apply", "llama_cpp", "succeeded")
	strata := dockOperation(t, f, "apply", "strata", "succeeded")
	if strata.ReadyToken == "" || strata.ReadyToken == native.ReadyToken || f.instance.ControlSnapshot().Engine != "strata" {
		t.Fatal("missing distinct engine ready identity")
	}
	// Old ready token fails at the real product proxy; no blind reconnect replay.
	request, _ := http.NewRequest("POST", f.front.URL+"/api/v1/instances/router/proxy/v1/chat/completions", strings.NewReader(`{"model":"alpha","messages":[{"role":"user","content":"SYNTHETIC"}],"max_tokens":8}`))
	request.Header.Set("Authorization", "Bearer synthetic-management-key")
	request.Header.Set("X-Ready-Token", native.ReadyToken)
	response, err := f.front.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode < 400 {
		t.Fatal("old token admitted after switch")
	}
	// Current exact identity reaches the owned synthetic Strata HTTP process.
	request, _ = http.NewRequest("POST", f.front.URL+"/api/v1/instances/router/proxy/v1/chat/completions", strings.NewReader(`{"model":"alpha","messages":[{"role":"user","content":"SYNTHETIC"}],"max_tokens":8}`))
	request.Header.Set("Authorization", "Bearer synthetic-management-key")
	request.Header.Set("X-Ready-Token", strata.ReadyToken)
	response, err = f.front.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("exact inference: %d", response.StatusCode)
	}
	for _, path := range []string{"/v1/load", "/v1/unload", "/config", "/settings", "/mcp"} {
		code, _ := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/proxy"+path, map[string]string{"model": "alpha"})
		if code < 400 {
			t.Fatal("unprotected Strata route", path)
		}
	}
	back := dockOperation(t, f, "apply", "llama_cpp", "succeeded")
	if back.ReadyToken == strata.ReadyToken || f.instance.ControlSnapshot().Engine != "llama_cpp" {
		t.Fatal("reverse switch failed")
	}
	dockOperation(t, f, "stop", "", "succeeded")
	dockOperation(t, f, "apply", "strata", "succeeded")
	dockOperation(t, f, "unload", "", "succeeded")
	if f.instance.IsRunning() || f.instance.ControlSnapshot().ReadyToken != "" {
		t.Fatal("unload left lazy-reload foreground owner")
	}
	conn, e := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(f.instance.GetPort())), 100*time.Millisecond)
	if e == nil {
		conn.Close()
		t.Fatal("owned Strata port not released")
	}
}
func TestModelDockStrataNegativeReadyControls(t *testing.T) {
	for _, mode := range []string{"health_only", "wrong_service", "wrong_model", "wrong_engine"} {
		t.Run(mode, func(t *testing.T) {
			f := strataFixture(t, mode)
			dockOperation(t, f, "apply", "strata", "failed")
			if f.instance.IsRunning() || f.instance.ControlSnapshot().ReadyToken != "" {
				t.Fatal("failed exact probe retained owner or token")
			}
		})
	}
}
func TestModelDockStrataWrongInferenceAndStubbornTree(t *testing.T) {
	for _, mode := range []string{"wrong_inference", "stubborn_tree"} {
		t.Run(mode, func(t *testing.T) {
			f := strataFixture(t, mode)
			op := dockOperation(t, f, "apply", "strata", "succeeded")
			for _, stream := range []bool{false, true} {
				body := fmt.Sprintf(`{"model":"alpha","messages":[{"role":"user","content":"SYNTHETIC"}],"max_tokens":8,"stream":%t}`, stream)
				req, _ := http.NewRequest("POST", f.front.URL+"/api/v1/instances/router/proxy/v1/chat/completions", strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer synthetic-management-key")
				req.Header.Set("X-Ready-Token", op.ReadyToken)
				resp, err := f.front.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if mode == "wrong_inference" && resp.StatusCode != 502 {
					t.Fatalf("wrong response identity admitted: %d", resp.StatusCode)
				}
				if mode != "wrong_inference" && resp.StatusCode != 200 {
					t.Fatal(resp.StatusCode)
				}
			}
			dockOperation(t, f, "stop", "", "succeeded")
			if f.instance.IsRunning() {
				t.Fatal("owned stubborn tree retained")
			}
		})
	}
}

// Exercises actual product HTTP, SQLite, reservations and owned foreground trees.
// Only the model engine, resource observation and external Agent are synthetic.
func TestModelDockStrataExternalTuningHTTP(t *testing.T) {
	f := strataFixture(t, "", syntheticN1Resources)
	a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
	pin := *f.instance.GetOptions().Control.Models["alpha"].Strata
	python, _ := exec.LookPath("python3")
	python, _ = filepath.Abs(python)
	pin.Config = filepath.Join(t.TempDir(), "synthetic-strata.json")
	b, _ := json.Marshal(map[string]any{"exe": python, "args": []string{"--model", filepath.Join(f.cfg.N1.Roots["fixture"], "synthetic.gguf")}, "model_name": pin.ModelName, "backend": "cuda"})
	if err := os.WriteFile(pin.Config, b, 0600); err != nil {
		t.Fatal(err)
	}
	pin.ConfigSHA256 = syntheticDigest(t, pin.Config)
	f.cfg.N1.StrataModels = map[string]config.StrataModel{a["manifest_digest"].(string): pin}
	// Administrator pin is part of registration, before the tuner's original snapshot.
	register := n1Envelope(f, "register-strata-pin")
	register["artifact_id"] = a["artifact_id"]
	n1Call(t, f, "POST", "inventory/register", register, 200)
	key := "synthetic-management-key"
	script, _ := filepath.Abs("../../tools/evaluator/synthetic_strata_tune_http.py")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, f.front.URL, t.TempDir(), key, a["artifact_id"].(string), a["manifest_digest"].(string))
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.CombinedOutput()
	t.Logf("SYNTHETIC external Agent / real N1 HTTP:\n%s", out)
	if err != nil {
		t.Fatal(err)
	}
}

func TestModelDockCapacityUnknownHTTP(t *testing.T) {
	f := strataFixture(t, "", func(context.Context) resources.Reading {
		return resources.Reading{System: resources.SystemReading{At: time.Now(), Source: "SYNTHETIC/unknown", MemoryReason: "synthetic unavailable"}}
	})
	a := n1RegisterIdentityHTTP(t, f, n1IdentityOnlyGGUF())
	req := n1Envelope(f, "capacity-unknown")
	req["candidates"] = []any{map[string]any{"candidate_id": "one", "artifact_id": a["artifact_id"], "artifact_manifest_digest": a["manifest_digest"], "deployment": map[string]any{"context": 4096}, "request": map[string]any{"template_version": "synthetic-v1", "parameters": map[string]any{"max_tokens": 8}}}}
	req["wall_seconds"], req["attempt_seconds"], req["cleanup_seconds"] = 60, 20, 5
	req["budget"] = map[string]any{"requests": 1, "tokens": 8, "bytes": 65536}
	req["notice_ref"], req["not_before"] = "SYNTHETIC", time.Now().Add(-time.Second).UnixMilli()
	req["fixture_version"], req["purpose"], req["parameter_ranges"] = "synthetic-v1", "synthetic_only", map[string]any{"context": []int{4096, 4096}}
	req["required_capacity"] = map[string]any{"ram_mib": 1, "gpu_free_mib": map[string]any{}}
	code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/evaluation-runs", req)
	if code < 400 || !strings.Contains(string(b), "required_capacity_unknown_or_insufficient") {
		t.Fatalf("unknown capacity admitted: %d %s", code, b)
	}
	if f.instance.IsRunning() {
		t.Fatal("capacity rejection started an owner")
	}
}

func TestModelDockLLMFitRestrictedCLI(t *testing.T) {
	f := strataFixture(t, "")
	f.contract = readControlAPI(t)
	script, _ := filepath.Abs("../../tools/synthetic/engine.py")
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "synthetic-llmfit")
	if err = os.WriteFile(executable, data, 0700); err != nil {
		t.Fatal(err)
	}
	f.cfg.N1.LLMFit = config.LLMFitConfig{Command: executable, SHA256: syntheticDigest(t, executable)}
	request := n1Envelope(f, "llmfit-once")
	code, b := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/llmfit", request)
	if code != 200 || !strings.Contains(string(b), "SYNTHETIC/example") || strings.Contains(string(b), "NOT_EXPORTED_SYNTHETIC") {
		t.Fatalf("recommendation: %d %s", code, b)
	}
	f.contract.response(t, "POST", "/api/v1/instances/{name}/llmfit", code, b)
	var result map[string]any
	_ = json.Unmarshal(b, &result)
	for _, event := range result["events"].([]any) {
		e := event.(map[string]any)
		if e["event_type"] == "llmfit_recommendation" {
			schemas := object(object(f.contract["components"])["schemas"])
			if err := f.contract.validate(object(schemas["LLMFitRecommendation"]), e["payload"]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if result["state"] != "succeeded" || result["cleanup_state"] != "released" {
		t.Fatal(result)
	}
	code, again := f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/llmfit", request)
	var readback map[string]any
	_ = json.Unmarshal(again, &readback)
	if code != 200 || readback["run_id"] != result["run_id"] {
		t.Fatal("recommendation replay did not query durable result")
	}
	request = n1Envelope(f, "llmfit-raw")
	request["args"] = []string{"pull", "forbidden"}
	code, _ = f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/llmfit", request)
	if code < 400 {
		t.Fatal("raw CLI authority accepted")
	}
	if err = os.WriteFile(executable, []byte("changed"), 0700); err != nil {
		t.Fatal(err)
	}
	code, b = f.call(t, "synthetic-management-key", "GET", "/api/v1/instances/router/llmfit", nil)
	if code != 200 || !strings.Contains(string(b), `"available":false`) {
		t.Fatal(string(b))
	}
	// Unchanged stopped configuration is still recoverable; estimates never load.
	s := f.instance.ControlSnapshot()
	if f.instance.IsRunning() || s.ReadyToken != "" {
		t.Fatal("llmfit loaded an engine")
	}
	_, _ = f.manager.(manager.ControlManager).RecoverControl(context.Background(), "router", s.BootID, s.Revision)
}
