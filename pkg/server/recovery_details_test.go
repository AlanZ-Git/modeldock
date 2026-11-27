package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llamactl/pkg/config"
	"llamactl/pkg/instance"
	"llamactl/pkg/resourcepolicy"
)

func TestControlRecoveryDetailsRealHTTP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	router, _, _ := p3HTTPFixtureConfigured(t, func(c *config.AppConfig, o *instance.Options) {
		c.Instances.PortRange = [2]int{port, port}
		o.BackendOptions.SetPort(port)
	})
	srv := httptest.NewServer(router)
	defer srv.Close()
	call := func(method, path string, body any) (int, []byte) {
		t.Helper()
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer synthetic-management-key")
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable control response")
		}
		b, _ = io.ReadAll(resp.Body)
		if strings.Contains(string(b), "synthetic-management-key") || strings.Contains(string(b), "synthetic-not-opened.gguf") {
			t.Fatal("unsafe snapshot/error")
		}
		return resp.StatusCode, b
	}
	path := "/api/v1/instances/protocol/control"
	_, b := call("GET", path, nil)
	var s instance.ControlSnapshot
	if json.Unmarshal(b, &s) != nil || s.State != "unknown" || !s.RecoveryRequired {
		t.Fatalf("snapshot: %s", b)
	}
	status, b := call("POST", "/api/v1/instances/protocol/operations", map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "action": "start", "idempotency_key": "synthetic-recovery-start"})
	if status != 409 {
		t.Fatalf("unknown guard: %d %s", status, b)
	}
	var e errorResponse
	_ = json.Unmarshal(b, &e)
	for _, required := range []string{"GET /api/v1/instances/{name}/control", "independently verify", "process-tree", "port release", "administrator", "PUT", "verified_stopped=true", "current GET", "server rechecks", "unknown", "No automatic unlock", "GET /api/v1/resource-policy", "never substitute"} {
		if e.Error != "recovery_required" || !strings.Contains(e.Details, required) {
			t.Fatalf("missing %q: %s", required, b)
		}
	}
	_, b = call("GET", "/api/v1/resource-policy", nil)
	var owner resourcepolicy.Snapshot
	if json.Unmarshal(b, &owner) != nil || owner.BootID == "" || owner.BootID == s.BootID {
		t.Fatalf("separate identity: %s", b)
	}
	status, _ = call("PUT", "/api/v1/resource-policy", map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "allow_ai": true})
	if status != 409 {
		t.Fatal("resource-policy accepted instance identity")
	}
	status, _ = call("PUT", path, map[string]any{"boot_id": owner.BootID, "expected_revision": owner.Revision, "verified_stopped": true})
	if status != 409 {
		t.Fatal("instance control accepted resource-policy identity")
	}
	status, _ = call("PUT", path, map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision + 1, "verified_stopped": true})
	if status != 409 {
		t.Fatal("recovery accepted stale revision")
	}
	status, _ = call("PUT", path, map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "verified_stopped": false})
	if status != 422 {
		t.Fatal("implicit verification allowed")
	}
	// Administrator assertion alone cannot override an independently occupied port.
	status, b = call("PUT", path, map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "verified_stopped": true})
	if status != 409 || !strings.Contains(string(b), "port_ownership_unknown") {
		t.Fatalf("port recheck bypassed: %d %s", status, b)
	}
	_, b = call("GET", path, nil)
	_ = json.Unmarshal(b, &s)
	if s.State != "unknown" || !s.RecoveryRequired {
		t.Fatal("failed recovery unlocked")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	// Independently verified port release; obtain current control identity again.
	_, b = call("GET", path, nil)
	_ = json.Unmarshal(b, &s)
	status, b = call("PUT", path, map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "verified_stopped": true})
	if status != 200 {
		t.Fatalf("verified recovery: %d %s", status, b)
	}
	_ = json.Unmarshal(b, &s)
	if s.State != "stopped" || s.Running || s.ReadyToken != "" || s.RecoveryRequired || s.ProcessGeneration != 0 {
		t.Fatal("recovery started/loaded engine")
	}
}
