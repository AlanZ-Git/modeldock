package server

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/manager"
)

func lpGlobalCall(t *testing.T, f *deploymentFixture, key, method, path string, body any, want int) map[string]any {
	t.Helper()
	code, b := f.call(t, key, method, path, body)
	if code != want {
		t.Fatalf("%s %s: want%d got%d %s", method, path, want, code, b)
	}
	var out map[string]any
	if json.Unmarshal(b, &out) != nil {
		t.Fatalf("not JSON: %s", b)
	}
	return out
}

func lpTargetEnvelope(t *testing.T, f *deploymentFixture, name, key string) map[string]any {
	t.Helper()
	s := lpGlobalCall(t, f, "synthetic-management-key", "GET", "/api/v1/instances/"+name+"/inventory", nil, 200)
	return map[string]any{"boot_id": s["boot_id"], "expected_revision": s["revision"], "idempotency_key": key}
}

func lpTargetWait(t *testing.T, f *deploymentFixture, key, path string, ready bool) map[string]any {
	t.Helper()
	until := time.Now().Add(15 * time.Second)
	for time.Now().Before(until) {
		use := lpGlobalCall(t, f, key, "GET", path, nil, 200)
		if ready && use["ready_token"] != nil && use["ready_token"] != "" {
			return use
		}
		if use["frozen_at"] != nil {
			if ready || use["cleanup_state"] != "released" {
				t.Fatal("target use failed", use)
			}
			return use
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("target use timed out")
	return nil
}

func TestLoadProfilesGlobalResolutionPermissionsHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	second := lpSecondInstance(t, f, a)
	key, keyID := n1Key(t, f, "global-owning-target", []string{"discover", "recipe_write", "service_use"})
	spec := getCurrentSpec(t, f)
	call := func(key, method, path string, body any, want int) map[string]any {
		out := lpGlobalCall(t, f, key, method, path, body, want)
		if want >= 200 && want < 300 {
			parsed, _ := url.Parse(path)
			template := parsed.Path
			if strings.HasPrefix(template, "/api/v1/load-profiles/") && template != "/api/v1/load-profiles/use" {
				suffix := ""
				if strings.HasSuffix(template, "/use") {
					suffix = "/use"
				}
				template = "/api/v1/load-profiles/{id}" + suffix
			} else if strings.HasPrefix(template, "/api/v1/instances/") && strings.HasSuffix(template, "/load-profiles") {
				template = "/api/v1/instances/{name}/load-profiles"
			} else if template != "/api/v1/load-profiles" && template != "/api/v1/load-profiles/use" {
				return out
			}
			if body != nil {
				spec.request(t, method, template, mustJSON(t, body))
			}
			spec.response(t, method, template, want, mustJSON(t, out))
		}
		return out
	}
	for i, engine := range []string{"llama_cpp", "strata"} {
		owner := "router"
		if i == 1 {
			owner = "second"
		}
		scoped := "/api/v1/instances/" + owner + "/load-profiles"
		p := call("synthetic-management-key", "POST", scoped, lpBody(a, "global selected "+engine, engine), 201)
		id, name := p["profile_id"].(string), p["name"].(string)
		exact := "/api/v1/load-profiles/" + id
		named := "/api/v1/load-profiles?name=" + url.QueryEscape(name)
		other := "strata"
		if engine == "strata" {
			other = "llama_cpp"
		}
		for _, path := range []string{exact, named} {
			got := call("synthetic-management-key", "GET", path, nil, 200)
			if !reflect.DeepEqual(got, p) {
				t.Fatal("global lookup wrong owner/id", got, p)
			}
			sep := "?"
			if strings.Contains(path, "?") {
				sep = "&"
			}
			call("synthetic-management-key", "GET", path+sep+"engine="+engine, nil, 200)
			call("synthetic-management-key", "GET", path+sep+"engine="+other, nil, 409)
			call("synthetic-management-key", "GET", path+sep+"unknown=1", nil, 422)
			call("", "GET", path, nil, 401)
		}
		use := lpTargetEnvelope(t, f, owner, "global-use-"+engine)
		use["profile_name"], use["engine"] = name, engine
		if owner == "second" {
			for _, path := range []string{exact, named} {
				denied := call(key, "GET", path, nil, 403)
				if strings.Contains(string(mustJSON(t, denied)), id) {
					t.Fatal("denial leaked profile")
				}
				call(key, "DELETE", path, map[string]any{"admin_pin": "0042"}, 403)
			}
			call(key, "POST", "/api/v1/load-profiles/use", use, 403)
			if err := f.n1Store.SetCapabilities(context.Background(), keyID, second.ID, []string{"discover", "recipe_write", "service_use"}); err != nil {
				t.Fatal(err)
			}
			call(key, "GET", named, nil, 200)
		}
		// The service route does not manufacture an owning-target control envelope.
		stale := lpTargetEnvelope(t, f, owner, "stale-global-"+engine)
		stale["profile_id"], stale["expected_revision"] = id, uint64(999999)
		call(key, "POST", "/api/v1/load-profiles/use", stale, 409)
		stale["boot_id"] = "not-the-current-boot"
		call(key, "POST", "/api/v1/load-profiles/use", stale, 409)
		both := lpTargetEnvelope(t, f, owner, "both-global-"+engine)
		both["profile_id"], both["profile_name"] = id, name
		call(key, "POST", "/api/v1/load-profiles/use", both, 422)
		bad := lpTargetEnvelope(t, f, owner, "engine-global-"+engine)
		bad["profile_id"], bad["engine"] = id, other
		call(key, "POST", "/api/v1/load-profiles/use", bad, 409)
		bad["engine"], bad["unknown"] = engine, true
		call(key, "POST", "/api/v1/load-profiles/use", bad, 422)
		// Name collection for native, exact ID selector for Strata; no guessed target.
		if owner == "second" {
			delete(use, "profile_name")
			use["profile_id"] = id
		}
		accepted := call(key, "POST", "/api/v1/load-profiles/use", use, 202)
		runPath := "/api/v1/instances/" + owner + "/service-uses/" + accepted["run_id"].(string)
		ready := lpTargetWait(t, f, key, runPath, true)
		if ready["generation_source"] != "caller_per_request" {
			t.Fatal(ready)
		}
		s, err := f.manager.(manager.ControlManager).ControlStatus(owner)
		if err != nil || s.Engine != engine {
			t.Fatal("global use wrong target/engine", s, err)
		}
		call(key, "POST", runPath+"/release", lpTargetEnvelope(t, f, owner, "release-global-"+engine), 200)
		lpTargetWait(t, f, key, runPath, false)
		if i == 0 {
			// The service exact-ID/use variant works with management auth too,
			// without body selectors or an engine requirement.
			accepted = call("synthetic-management-key", "POST", exact+"/use", lpTargetEnvelope(t, f, owner, "global-id-management"), 202)
			runPath = "/api/v1/instances/" + owner + "/service-uses/" + accepted["run_id"].(string)
			lpTargetWait(t, f, "synthetic-management-key", runPath, true)
			call("synthetic-management-key", "POST", runPath+"/release", lpTargetEnvelope(t, f, owner, "global-id-management-release"), 200)
			lpTargetWait(t, f, "synthetic-management-key", runPath, false)
		}
		for _, pin := range []any{nil, 42, "wrong", "004", "００４２"} {
			body := map[string]any{}
			if pin != nil {
				body["admin_pin"] = pin
			}
			call(key, "DELETE", named, body, 403)
		}
		config, err := os.ReadFile(f.cfg.ConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(f.cfg.ConfigPath, []byte("load_profiles:\n  admin_pin: \"\"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		call(key, "DELETE", named, map[string]any{"admin_pin": "0042"}, 403)
		if err = os.WriteFile(f.cfg.ConfigPath, config, 0600); err != nil {
			t.Fatal(err)
		}
		call(key, "DELETE", exact, map[string]any{"admin_pin": "0042", "engine": other}, 409)
		call(key, "DELETE", named, map[string]any{"admin_pin": "0042", "unknown": true}, 403)
		call(key, "GET", exact, nil, 200)
		delPath := named
		if i == 1 {
			delPath = exact
		}
		deleted := call(key, "DELETE", delPath, map[string]any{"admin_pin": "0042", "engine": engine}, 200)
		if deleted["profile_id"] != id {
			t.Fatal("wrong file deleted", deleted)
		}
		call(key, "GET", named, nil, 404)
		call(key, "GET", exact, nil, 404)
		call(key, "POST", exact+"/use", lpTargetEnvelope(t, f, owner, "deleted-global-"+engine), 404)
	}
	call("synthetic-management-key", "GET", "/api/v1/load-profiles", nil, 422)
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestLoadProfilesManualGlobalAmbiguityHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	lpSecondInstance(t, f, a)
	first := lpSave(t, f, a, "manual duplicate", "llama_cpp")
	second := lpGlobalCall(t, f, "synthetic-management-key", "POST", "/api/v1/instances/second/load-profiles", lpBody(a, "before manual edit", "strata"), 201)
	second["name"] = first["name"]
	file := filepath.Join(f.cfg.DataDir, "load-profiles", second["profile_id"].(string)+".json")
	if err := os.WriteFile(file, mustJSON(t, second), 0600); err != nil {
		t.Fatal(err)
	}
	for restart := 0; restart < 2; restart++ {
		for _, prefix := range []string{"/api/v1", "/api/v1/instances/router", "/api/v1/instances/second"} {
			path := prefix + "/load-profiles?name=" + url.QueryEscape(first["name"].(string))
			lpGlobalCall(t, f, "synthetic-management-key", "GET", path, nil, 409)
			lpGlobalCall(t, f, "synthetic-management-key", "DELETE", path, map[string]any{"admin_pin": "0042"}, 409)
			// Resolution conflicts before envelope checks, never selecting own/first match.
			lpGlobalCall(t, f, "synthetic-management-key", "POST", prefix+"/load-profiles/use", map[string]any{"profile_name": first["name"]}, 409)
		}
		for _, p := range []map[string]any{first, second} {
			got := lpGlobalCall(t, f, "synthetic-management-key", "GET", "/api/v1/load-profiles/"+p["profile_id"].(string), nil, 200)
			if got["instance"] != p["instance"] || got["profile_id"] != p["profile_id"] {
				t.Fatal("ambiguous name corrupted ID resolution")
			}
		}
		if restart == 0 {
			lpRestart(t, f)
		}
	}
	// Exact ID deletion still selects one file; the remaining name becomes unique.
	lpGlobalCall(t, f, "synthetic-management-key", "DELETE", "/api/v1/load-profiles/"+second["profile_id"].(string), map[string]any{"admin_pin": "0042"}, 200)
	got := lpGlobalCall(t, f, "synthetic-management-key", "GET", "/api/v1/load-profiles?name="+url.QueryEscape(first["name"].(string)), nil, 200)
	if got["profile_id"] != first["profile_id"] {
		t.Fatal(got)
	}
}

func TestLoadProfilesRenameOnlyEngineHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	doc := readControlAPI(t)
	for _, engine := range []string{"llama_cpp", "strata"} {
		p := lpSave(t, f, a, "before rename "+engine, engine)
		path := "load-profiles/" + p["profile_id"].(string)
		req := map[string]any{"name": "after rename " + engine, "expected_version": 1}
		doc.request(t, "PUT", "/api/v1/instances/{name}/load-profiles/{id}", mustJSON(t, req))
		renamed := lpCall(t, f, "PUT", path, req, 200)
		old := p["versions"].([]any)[0].(map[string]any)
		fresh := renamed["versions"].([]any)[1].(map[string]any)
		for _, field := range []string{"engine", "artifact_id", "artifact_manifest_digest", "parameters"} {
			if !reflect.DeepEqual(old[field], fresh[field]) {
				t.Fatal("rename changed loading", field, old, fresh)
			}
		}
		lpCall(t, f, "PUT", path, req, 409)
		req["expected_version"], req["engine"] = 2, engine
		doc.request(t, "PUT", "/api/v1/instances/{name}/load-profiles/{id}", mustJSON(t, req))
		renamed = lpCall(t, f, "PUT", path, req, 200)
		if renamed["version"] != float64(3) {
			t.Fatal(renamed)
		}
		req["expected_version"] = 3
		other := "strata"
		if engine == "strata" {
			other = "llama_cpp"
		}
		req["engine"] = other
		lpCall(t, f, "PUT", path, req, 409)
		delete(req, "engine")
		req["unknown"] = true
		lpCall(t, f, "PUT", path, req, 422)
		delete(req, "unknown")
		// Even null/empty loading submissions must explicitly name the bound engine.
		for field, value := range map[string]any{"parameters": nil, "artifact_id": "", "artifact_manifest_digest": ""} {
			req[field] = value
			lpCall(t, f, "PUT", path, req, 422)
			delete(req, field)
		}
		got := lpCall(t, f, "GET", path, nil, 200)
		if !reflect.DeepEqual(got, renamed) {
			t.Fatal("failed rename changed profile")
		}
		lpCall(t, f, "GET", "load-profiles?name="+url.QueryEscape(p["name"].(string)), nil, 404)
	}
}
