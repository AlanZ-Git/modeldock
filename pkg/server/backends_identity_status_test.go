//go:build linux

package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"llamactl/pkg/config"
	"llamactl/pkg/instance"
)

func TestConfiguredEngineIdentityMismatchUnknownHTTP(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	for _, mode := range []string{"mismatch", "unknown", "failure"} {
		t.Run(mode, func(t *testing.T) {
			router, _, _ := p3HTTPFixtureConfigured(t, func(c *config.AppConfig, _ *instance.Options) {
				c.Backends.LlamaCpp = probeBackend(a, mode)
				c.Backends.LlamaCpp.Args = nil
			})
			w := httptest.NewRecorder()
			router.ServeHTTP(w, admittedRequest("GET", "/api/v1/instances/protocol/control?probe_engine=true", ""))
			if w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			assertProbeNoLeaks(t, w.Body.String(), marker, a)
			var s instance.ControlSnapshot
			if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
				t.Fatal(err)
			}
			want := "unknown"
			if mode == "mismatch" {
				want = "mismatch"
			}
			if s.ObservedEngine.Status != want || s.EngineIdentitySource != "adaptation-baseline" || s.EngineIdentity != "llama.cpp/v1.0.0/"+instance.LlamaSourceCommit || s.State != "unknown" || !s.RecoveryRequired || s.ReadyToken != "" {
				t.Fatalf("identity/guard: %+v", s)
			}
			if mode == "mismatch" && (s.ObservedEngine.Build != "b11717" || s.ObservedEngine.Commit != "848bbda90" || s.ObservedEngine.BaselineMatch != "mismatch") {
				t.Fatalf("mismatch not exposed: %+v", s.ObservedEngine)
			}
			if mode != "mismatch" && (s.ObservedEngine.Build != "" || s.ObservedEngine.Commit != "" || s.ObservedEngine.BaselineMatch != "unknown") {
				t.Fatal("invented unknown identity")
			}
		})
	}
}

func TestConfiguredLlamaProbeAuthenticatedRoutes(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	router, _, _ := p3HTTPFixtureConfigured(t, func(c *config.AppConfig, _ *instance.Options) {
		c.Backends.LlamaCpp = probeBackend(a, "success")
		c.Backends.LlamaCpp.Args = nil
	})
	for _, endpoint := range []string{"version", "devices", "help"} {
		path := "/api/v1/backends/llama-cpp/" + endpoint
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 {
			t.Fatalf("anonymous %s: %d", endpoint, w.Code)
		}
		w = httptest.NewRecorder()
		router.ServeHTTP(w, admittedRequest("GET", path, ""))
		if w.Code != 200 || w.Header().Get("X-Engine-Probe-Source") != "configured-executable" {
			t.Fatalf("%s: %d %s", endpoint, w.Code, w.Body.String())
		}
		assertProbeNoLeaks(t, w.Body.String(), marker, a)
	}
}
