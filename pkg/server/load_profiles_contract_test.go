package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/instance"
	"llamactl/pkg/manager"
)

func lpSecondInstance(t *testing.T, f *deploymentFixture, a map[string]any) *instance.Instance {
	t.Helper()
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
	m := opts.Control.Models[a["artifact_id"].(string)]
	pin := f.cfg.N1.StrataModels[a["manifest_digest"].(string)]
	m.Strata = &pin
	opts.Control.Models[a["artifact_id"].(string)] = m
	opts.Control.Target = a["artifact_id"].(string)
	if err = f.instance.SelectEngine(opts, "strata"); err != nil {
		t.Fatal(err)
	}
	// The configured N1/profile layer permits multiple controlled descriptors,
	// still sharing the existing single-use/foreground-tree admission domain.
	second, err := f.manager.CreateInstance("second", opts)
	if err != nil {
		t.Fatal(err)
	}
	cm := f.manager.(manager.ControlManager)
	s, err := cm.ControlStatus(second.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cm.RecoverControl(context.Background(), second.Name, s.BootID, s.Revision); err != nil {
		t.Fatal(err)
	}
	return second
}

func TestLoadProfilesGlobalNamesAcrossInstancesHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	second := lpSecondInstance(t, f, a)
	paths := []string{"/api/v1/instances/router/load-profiles", "/api/v1/instances/second/load-profiles"}
	engines := []string{"llama_cpp", "strata"}
	type result struct {
		status int
		body   []byte
	}
	parallel := func(method string, targets []string, bodies []map[string]any) []result {
		t.Helper()
		start := make(chan struct{})
		channels := []chan result{make(chan result, 1), make(chan result, 1)}
		for i := range 2 {
			go func() {
				<-start
				status, body := f.call(t, "synthetic-management-key", method, targets[i], bodies[i])
				channels[i] <- result{status, body}
			}()
		}
		close(start)
		return []result{<-channels[0], <-channels[1]}
	}
	assertOneConflict := func(results []result, success int) {
		t.Helper()
		counts := map[int]int{}
		for _, r := range results {
			counts[r.status]++
			if r.status == 409 && (!strings.Contains(string(r.body), "load_profile_name_conflict") || strings.Contains(string(r.body), "profile_id")) {
				t.Fatalf("conflict leaks profile or wrong reason: %s", r.body)
			}
		}
		if counts[success] != 1 || counts[409] != 1 {
			t.Fatalf("not exactly one success/conflict: %+v, bodies %s %s", counts, results[0].body, results[1].body)
		}
	}
	// The same exact unprefixed name is reserved across both instances/engines.
	for i := range 4 {
		name := fmt.Sprintf("simultaneous %d", i)
		results := parallel("POST", paths, []map[string]any{lpBody(a, name, engines[0]), lpBody(a, name, engines[1])})
		assertOneConflict(results, 201)
	}
	profiles := make([]map[string]any, 2)
	for i := range 2 {
		code, b := f.call(t, "synthetic-management-key", "POST", paths[i], lpBody(a, fmt.Sprintf("private-%d", i), engines[i]))
		if code != 201 || json.Unmarshal(b, &profiles[i]) != nil {
			t.Fatalf("save instance %d: %d %s", i, code, b)
		}
	}
	updatePaths := []string{paths[0] + "/" + profiles[0]["profile_id"].(string), paths[1] + "/" + profiles[1]["profile_id"].(string)}
	updates := []map[string]any{{"name": "one global updated name"}, {"name": "one global updated name", "engine": engines[1]}}
	for i := range 2 {
		updates[i]["expected_version"] = 1
	}
	assertOneConflict(parallel("PUT", updatePaths, updates), 200)
	for i := range 2 {
		// Query does not require/reinterpret an engine; only own instance appears.
		code, b := f.call(t, "synthetic-management-key", "GET", updatePaths[i], nil)
		var p map[string]any
		if code != 200 || json.Unmarshal(b, &p) != nil {
			t.Fatalf("read %d %s", code, b)
		}
		if p["name"] != "one global updated name" && (p["name"] != fmt.Sprintf("private-%d", i) || p["version"] != float64(1)) {
			t.Fatal("conflicting rename changed loser", p)
		}
	}
	key, keyID := n1Key(t, f, "only-router-profiles", []string{"discover", "recipe_write", "service_use"})
	foreignName := profiles[1]["name"].(string)
	// Resolve the second profile's current name after the concurrent update.
	_, b := f.call(t, "synthetic-management-key", "GET", updatePaths[1], nil)
	var foreign map[string]any
	json.Unmarshal(b, &foreign)
	foreignName = foreign["name"].(string)
	for _, route := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"GET", paths[0] + "?name=" + url.QueryEscape(foreignName), nil, 404},
		{"GET", paths[0] + "/" + profiles[1]["profile_id"].(string), nil, 404},
		{"DELETE", paths[0] + "?name=" + url.QueryEscape(foreignName), map[string]any{"admin_pin": "0042"}, 404},
		{"POST", paths[0] + "/use", map[string]any{"profile_name": foreignName}, 404},
		{"POST", paths[0], lpBody(a, foreignName, "llama_cpp"), 409},
		{"GET", paths[1], nil, 403},
		{"GET", paths[1] + "?name=" + url.QueryEscape(foreignName), nil, 403},
		{"DELETE", updatePaths[1], map[string]any{"admin_pin": "0042"}, 403},
	} {
		code, raw := f.call(t, key, route.method, route.path, route.body)
		if code != route.want || strings.Contains(string(raw), profiles[1]["profile_id"].(string)) {
			t.Fatalf("scope/name reservation: %s %s: %d %s", route.method, route.path, code, raw)
		}
	}
	// A grant remains bound to its actual target, never global discovery.
	if err := f.n1Store.SetCapabilities(context.Background(), keyID, second.ID, []string{"discover"}); err != nil {
		t.Fatal(err)
	}
	code, b := f.call(t, key, "GET", paths[1]+"?name="+url.QueryEscape(foreignName), nil)
	if code != 200 || !strings.Contains(string(b), profiles[1]["profile_id"].(string)) {
		t.Fatalf("explicit target capability: %d %s", code, b)
	}
	code, _ = f.call(t, "synthetic-management-key", "GET", "/api/v1/instances/second/recipes", nil)
	if code != 404 {
		t.Fatal("legacy recipe authority expanded", code)
	}
	// Global reservation survives restart without an index; manual file authority
	// and old recipe/history tests remain covered by the preceding full/race suite.
	lpRestart(t, f)
	code, b = f.call(t, "synthetic-management-key", "POST", paths[0], lpBody(a, foreignName, "llama_cpp"))
	if code != 409 {
		t.Fatalf("restart lost global name reservation: %d %s", code, b)
	}
	// The additional instance is not a save-only stub: its own control/use/ready/
	// inference/release paths retain actual target-instance identity after restart.
	cm := f.manager.(manager.ControlManager)
	s, err := cm.ControlStatus(second.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cm.RecoverControl(context.Background(), second.Name, s.BootID, s.Revision); err != nil {
		t.Fatal(err)
	}
	secondEnvelope := func(id string) map[string]any {
		s, err := cm.ControlStatus(second.Name)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "idempotency_key": id}
	}
	code, b = f.call(t, "synthetic-management-key", "POST", updatePaths[1]+"/use", secondEnvelope("second-actual-use"))
	var accepted map[string]any
	if code != 202 || json.Unmarshal(b, &accepted) != nil {
		t.Fatalf("second accept: %d %s", code, b)
	}
	runPath := "/api/v1/instances/second/service-uses/" + accepted["run_id"].(string)
	wait := func(ready bool) map[string]any {
		until := time.Now().Add(15 * time.Second)
		for time.Now().Before(until) {
			code, b := f.call(t, "synthetic-management-key", "GET", runPath, nil)
			var use map[string]any
			if code != 200 || json.Unmarshal(b, &use) != nil {
				t.Fatalf("second read: %d %s", code, b)
			}
			if ready && use["ready_token"] != nil && use["ready_token"] != "" {
				return use
			}
			if use["frozen_at"] != nil {
				if ready || use["cleanup_state"] != "released" {
					t.Fatal("second use failed", use)
				}
				return use
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("second use timed out")
		return nil
	}
	ready := wait(true)
	blocked := n1Envelope(f, "other-profile-cannot-overlap")
	code, b = f.call(t, "synthetic-management-key", "POST", updatePaths[0]+"/use", blocked)
	if code != 409 {
		t.Fatalf("second-instance use bypassed single lane: %d %s", code, b)
	}
	blocked = n1Envelope(f, "other-control-cannot-overlap")
	blocked["action"] = "start"
	code, b = f.call(t, "synthetic-management-key", "POST", "/api/v1/instances/router/operations", blocked)
	if code != 409 || f.instance.IsRunning() {
		t.Fatalf("control bypassed single lane: %d %s", code, b)
	}
	code, b = lpHeaders(t, f, "synthetic-management-key", "POST", "/api/v1/instances/second/proxy/v1/chat/completions",
		map[string]any{"model": ready["model"], "messages": []map[string]string{{"role": "user", "content": "SYNTHETIC second controlled instance"}}, "max_tokens": 37},
		map[string]string{"X-Service-Use": ready["use_id"].(string), "X-Ready-Token": ready["ready_token"].(string)})
	if code != 200 {
		t.Fatalf("second inference: %d %s", code, b)
	}
	code, b = f.call(t, "synthetic-management-key", "POST", runPath+"/release", secondEnvelope("second-release"))
	if code != 200 {
		t.Fatalf("second release: %d %s", code, b)
	}
	wait(false)
}

func TestLoadProfilesEngineBindingAndNameDeleteHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	for _, engine := range []string{"llama_cpp", "strata"} {
		name := "unprefixed daily " + engine
		p := lpSave(t, f, a, name, engine)
		path := "load-profiles/" + p["profile_id"].(string)
		update := lpBody(a, name, engine)
		update["expected_version"] = 1
		delete(update, "engine")
		lpCall(t, f, "PUT", path, update, 422)
		other := "strata"
		if engine == "strata" {
			other = "llama_cpp"
		}
		update["engine"] = other
		out := lpCall(t, f, "PUT", path, update, 409)
		if out["error"] != "load_profile_engine_mismatch" {
			t.Fatal(out)
		}
		useWrong := n1Envelope(f, "no-reinterpret-"+engine)
		useWrong["engine"] = other
		lpCall(t, f, "POST", path+"/use", useWrong, 409)
		lpCall(t, f, "DELETE", path, map[string]any{"admin_pin": "0042", "engine": other}, 409)
		lpCall(t, f, "GET", path+"?engine="+engine, nil, 200)
		lpCall(t, f, "GET", path+"?engine="+other, nil, 409)
		update["engine"] = engine
		lpCall(t, f, "PUT", path, update, 200)
		lpCall(t, f, "POST", path+"/restore", map[string]any{"expected_version": 2, "restore_version": 1}, 200)
		// No engine supplied for a name-resolved use; saved engine is authoritative.
		use := n1Envelope(f, "saved-engine-"+engine)
		use["profile_name"] = name
		use["engine"] = engine // redundant matching assertion is accepted
		accepted := lpCall(t, f, "POST", "load-profiles/use", use, 202)
		run := accepted["run_id"].(string)
		ready := lpWait(t, f, run, true)
		if ready["generation_source"] != "caller_per_request" {
			t.Fatal(ready)
		}
		if f.instance.ControlSnapshot().Engine != engine {
			t.Fatal("use reinterpreted saved engine", f.instance.ControlSnapshot().Engine, engine)
		}
		lpCall(t, f, "POST", "service-uses/"+run+"/release", n1Envelope(f, "release-"+engine), 200)
		lpWait(t, f, run, false)
		lpCall(t, f, "DELETE", "load-profiles?name="+url.QueryEscape(name), map[string]any{"admin_pin": "wrong"}, 403)
		lpCall(t, f, "GET", path, nil, 200)
		deleted := lpCall(t, f, "DELETE", "load-profiles?name="+url.QueryEscape(name), map[string]any{"admin_pin": "0042", "engine": engine}, 200)
		if deleted["profile_id"] != p["profile_id"] {
			t.Fatal("name deletion selected another profile", deleted)
		}
		lpCall(t, f, "GET", path, nil, 404)
		lpCall(t, f, "GET", "load-profiles?name="+url.QueryEscape(name), nil, 404)
		lpCall(t, f, "POST", path+"/use", n1Envelope(f, "deleted-new-"+engine), 404)
	}
}
