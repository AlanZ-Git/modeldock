package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lpHeaders(t *testing.T, f *deploymentFixture, key, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, f.front.URL+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := f.front.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out
}

func TestLoadProfilesOwnerPauseAndInstanceBoundariesHTTP(t *testing.T) {
	for _, engine := range []string{"llama_cpp", "strata"} {
		t.Run(engine, func(t *testing.T) {
			f, capture := loadFixture(t)
			a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
			if engine == "strata" {
				lpInstallStrata(t, f, a)
			}
			p := lpSave(t, f, a, "owner-bound", engine)
			id := p["profile_id"].(string)
			status, _ := f.call(t, "synthetic-management-key", "GET", "/api/v1/instances/nonexistent/load-profiles/"+id, nil)
			if status != 404 {
				t.Fatal("profile escaped instance", status)
			}
			bad := lpBody(a, "not-a-path", engine)
			bad["artifact_id"] = "../../outside-whitelist.gguf"
			status, _ = f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/load-profiles", bad)
			if status < 400 {
				t.Fatal("raw path substituted for verified artifact")
			}
			policy := f.cfg.ResourcePolicy.Snapshot()
			status, raw := f.call(t, "synthetic-management-key", "PUT", "/api/v1/resource-policy", map[string]any{"allow_ai": false, "boot_id": policy.BootID, "expected_revision": policy.Revision})
			if status != 200 {
				t.Fatalf("pause: %d %s", status, raw)
			}
			status, raw = f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/load-profiles/"+id+"/use", n1Envelope(f, "paused-profile-use"))
			if status != 409 || !strings.Contains(string(raw), "ai_paused") {
				t.Fatalf("paused use admitted: %d %s", status, raw)
			}
			if f.instance.IsRunning() {
				t.Fatal("paused use started engine")
			}
			if _, err := os.Stat(capture); err == nil {
				t.Fatal("paused use spawned synthetic child")
			}
			lpCall(t, f, "GET", "load-profiles/"+id, nil, 200)
			lpCall(t, f, "DELETE", "load-profiles/"+id, map[string]any{"admin_pin": "0042"}, 200)
		})
	}
}

func TestLoadProfilesAuthScopeSnapshotAndManualUnlinkHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	p := lpSave(t, f, a, "manual-in-use", "llama_cpp")
	id := p["profile_id"].(string)
	base := "/api/v1/instances/router/"
	for _, r := range []struct {
		method, path string
		body         any
	}{{"GET", "load-profiles", nil}, {"POST", "load-profiles", lpBody(a, "unauthorized", "llama_cpp")}, {"DELETE", "load-profiles/" + id, map[string]any{"admin_pin": "0042"}}, {"POST", "load-profiles/" + id + "/use", n1Envelope(f, "unauthorized-use")}} {
		code, _ := f.call(t, "", r.method, base+r.path, r.body)
		if code != 401 {
			t.Fatal("missing base auth", code)
		}
	}
	key, keyID := n1Key(t, f, "profile-controller", nil)
	for _, r := range []struct {
		method, path string
		body         any
	}{{"GET", "load-profiles", nil}, {"POST", "load-profiles", lpBody(a, "no-capability", "llama_cpp")}, {"DELETE", "load-profiles/" + id, map[string]any{"admin_pin": "0042"}}, {"POST", "load-profiles/" + id + "/use", n1Envelope(f, "no-capability-use")}} {
		code, _ := f.call(t, key, r.method, base+r.path, r.body)
		if code != 403 {
			t.Fatal("inherited capability", code)
		}
	}
	if err := f.n1Store.SetCapabilities(context.Background(), keyID, f.instance.ID, []string{"discover", "service_use", "inference"}); err != nil {
		t.Fatal(err)
	}
	code, raw := f.call(t, key, "POST", base+"load-profiles/"+id+"/use", n1Envelope(f, "scoped-use"))
	if code != 202 {
		t.Fatalf("%d %s", code, raw)
	}
	var accepted map[string]any
	json.Unmarshal(raw, &accepted)
	run := accepted["run_id"].(string)
	// Query through the same scope; administrator does not silently adopt a foreign use.
	var use map[string]any
	until := 0
	for until < 500 {
		code, raw = f.call(t, key, "GET", base+"service-uses/"+run, nil)
		if code != 200 {
			t.Fatalf("%d %s", code, raw)
		}
		json.Unmarshal(raw, &use)
		if use["ready_token"] != nil && use["ready_token"] != "" {
			break
		}
		if use["frozen_at"] != nil {
			t.Fatal("use failed", use)
		}
		until++
		time.Sleep(10 * time.Millisecond)
	}
	if use["ready_token"] == nil {
		t.Fatal("no ready token")
	}
	other, _ := n1Key(t, f, "other-profile-controller", []string{"service_use"})
	code, _ = f.call(t, other, "GET", base+"service-uses/"+run, nil)
	if code != 404 {
		t.Fatal("foreign scope read", code)
	}
	code, _ = f.call(t, other, "POST", base+"service-uses/"+run+"/release", n1Envelope(f, "foreign-release"))
	if code != 404 {
		t.Fatal("foreign release", code)
	}
	update := lpBody(a, "manual-in-use", "llama_cpp")
	update["expected_version"] = 1
	update["parameters"] = map[string]any{"context": 8192}
	lpCall(t, f, "PUT", "load-profiles/"+id, update, 200)
	code, raw = f.call(t, key, "GET", base+"service-uses/"+run, nil)
	json.Unmarshal(raw, &use)
	if use["profile_version"] != float64(1) {
		t.Fatal("accepted snapshot changed", use)
	}
	if err := os.Remove(filepath.Join(f.cfg.DataDir, "load-profiles", id+".json")); err != nil {
		t.Fatal(err)
	}
	lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
	lpCall(t, f, "POST", "load-profiles/"+id+"/use", n1Envelope(f, "new-manually-unlinked"), 404)
	// Actual scoped inference uses its frozen version despite update and manual unlink.
	request := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"SYNTHETIC frozen manual unlink"}],"max_tokens":17}`, use["model"])
	status, b := lpHeaders(t, f, key, "POST", "/llama-cpp/router/v1/chat/completions", json.RawMessage(request), map[string]string{"X-Service-Use": use["use_id"].(string), "X-Ready-Token": use["ready_token"].(string)})
	if status != 200 {
		t.Fatalf("snapshot inference %d %s", status, b)
	}
	status, _ = lpHeaders(t, f, key, "POST", "/llama-cpp/router/v1/chat/completions", json.RawMessage(request), map[string]string{"X-Service-Use": use["use_id"].(string), "X-Ready-Token": "wrong"})
	if status == 200 {
		t.Fatal("bad ready token allowed")
	}
	code, raw = f.call(t, key, "POST", base+"service-uses/"+run+"/release", n1Envelope(f, "scoped-release"))
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	for range 500 {
		r, err := f.n1Store.Get(context.Background(), run)
		if err != nil {
			t.Fatal(err)
		}
		if r.Cleanup == "released" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	lpRestart(t, f)
	lpCall(t, f, "GET", "load-profiles/"+id, nil, 404)
}
