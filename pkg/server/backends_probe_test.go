//go:build linux

package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/config"
	"llamactl/pkg/instance"
	"llamactl/pkg/resourcepolicy"
)

func syntheticProbeExecutables(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	a := filepath.Join(dir, "configured engine A with spaces")
	bdir := filepath.Join(dir, "path-B")
	if err := os.Mkdir(bdir, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "B-was-executed")
	if err := os.WriteFile(filepath.Join(bdir, "llama-server"), []byte("#!/bin/sh\nprintf B > '"+marker+"'\nprintf 'WRONG-PATH-B\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
printf '%s\n' "$1" >> "$0.calls"
[ "$#" = 1 ] || exit 21
[ -z "$LLAMA_ARG_MODEL" ] || exit 22
[ -z "$LLAMA_ARG_PORT" ] || exit 23
[ "$SYNTHETIC_RUNTIME" = 'backend-runtime-present' ] || exit 24
if [ "$SYNTHETIC_EXPECT_NO_KEY" = 1 ]; then
  [ -z "$LLAMA_API_KEY" ] || exit 26
fi
case "$SYNTHETIC_MODE" in
  failure) printf '%s\n' "$SYNTHETIC_SECRET" >&2; exit 7 ;;
  sleep) exec /bin/sleep 60 ;;
  overflow) /usr/bin/yes "$SYNTHETIC_SECRET" ;;
esac
printf '%s\n' "$LLAMA_API_KEY" "$SYNTHETIC_SECRET"
case "$1" in
 --version)
   case "$SYNTHETIC_MODE" in
     mismatch) printf 'version: 11717 (848bbda90)\n' >&2 ;;
     unknown) printf 'SYNTHETIC-no-build-identity\n' ;;
     *) printf 'version: 12359 (b1b770d90)\n' >&2 ;;
   esac ;;
 --help) printf 'SYNTHETIC-A-help\n' ;;
 --list-devices) printf 'SYNTHETIC-A-devices\n' ;;
 *) exit 25 ;;
esac
`
	if err := os.WriteFile(a, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bdir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LLAMA_API_KEY", "ambient-synthetic-key-must-not-escape")
	t.Setenv("LLAMA_ARG_MODEL", "ambient-model-must-not-reach-probe")
	t.Setenv("LLAMA_ARG_PORT", "9999")
	return a, marker
}

func probeBackend(a, mode string) config.BackendSettings {
	return config.BackendSettings{Command: `"` + a + `"`, Args: []string{"--api-key", "argument-secret-not-passed"}, Environment: map[string]string{
		"SYNTHETIC_MODE": mode, "SYNTHETIC_RUNTIME": "backend-runtime-present", "SYNTHETIC_SECRET": "explicit-synthetic-secret-not-for-response", "LLAMA_API_KEY": "explicit-synthetic-backend-key",
	}}
}

func assertProbeNoLeaks(t *testing.T, body, marker, command string) {
	t.Helper()
	for _, forbidden := range []string{"WRONG-PATH-B", "ambient-synthetic-key", "explicit-synthetic-secret", "explicit-synthetic-backend-key", "argument-secret", command} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("probe disclosed %q", forbidden)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("PATH B executed")
	}
}

func TestConfiguredLlamaProbeAllEndpoints(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	for _, endpoint := range []string{"version", "devices", "help"} {
		for _, mode := range []string{"success", "failure", "overflow", "deadline", "cancelled", "missing", "docker", "invalid"} {
			t.Run(endpoint+"/"+mode, func(t *testing.T) {
				cfg := config.AppConfig{}
				cfg.Backends.LlamaCpp = probeBackend(a, mode)
				want, code := 200, ""
				switch mode {
				case "failure":
					want, code = 502, "probe_failed"
				case "overflow":
					want, code = 502, "probe_output_limit"
				case "deadline", "cancelled":
					cfg.Backends.LlamaCpp.Environment["SYNTHETIC_MODE"] = "sleep"
					want, code = 504, "probe_timeout"
				case "missing":
					cfg.Backends.LlamaCpp.Command = `"` + a + ` missing"`
					want, code = 502, "probe_start_failed"
				case "docker":
					cfg.Backends.LlamaCpp.Docker = &config.DockerSettings{Enabled: true}
					want, code = 501, "probe_nonlocal_or_docker_unsupported"
				case "invalid":
					cfg.Backends.LlamaCpp.Command = `"` + a
					want, code = 502, "probe_command_invalid"
				}
				h := NewHandler(nil, nil, cfg, nil, nil)
				handler := h.LlamaServerVersionHandler()
				if endpoint == "help" {
					handler = h.LlamaServerHelpHandler()
				}
				if endpoint == "devices" {
					handler = h.LlamaServerListDevicesHandler()
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if mode == "deadline" {
					ctx, cancel = context.WithTimeout(context.Background(), 80*time.Millisecond)
					defer cancel()
				}
				if mode == "cancelled" {
					ctx, cancel = context.WithCancel(context.Background())
					defer cancel()
					timer := time.AfterFunc(80*time.Millisecond, cancel)
					defer timer.Stop()
					want, code = 408, "probe_cancelled"
				}
				r := httptest.NewRequest("GET", "/api/v1/backends/llama-cpp/"+endpoint, nil).WithContext(ctx)
				w := httptest.NewRecorder()
				start := time.Now()
				handler(w, r)
				if time.Since(start) > 5*time.Second {
					t.Fatal("probe exceeded request bound")
				}
				if w.Code != want || (code != "" && !strings.Contains(w.Body.String(), code)) {
					t.Fatalf("%d %s", w.Code, w.Body.String())
				}
				assertProbeNoLeaks(t, w.Body.String(), marker, a)
				if len(w.Body.Bytes()) > 131072 {
					t.Fatal("unbounded output")
				}
				if mode == "success" {
					if !strings.Contains(w.Body.String(), "[REDACTED]") || w.Header().Get("X-Engine-Probe-Source") != "configured-executable" {
						t.Fatal("missing redaction/source")
					}
					wantText := "SYNTHETIC-A-" + endpoint
					if endpoint == "version" {
						wantText = "version: 12359 (b1b770d90)"
					}
					if !strings.Contains(w.Body.String(), wantText) {
						t.Fatalf("wrong configured executable output: %s", w.Body.String())
					}
				}
			})
		}
	}
}

func TestConfiguredLlamaProbeAmbientKeyIsolated(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	cfg := config.AppConfig{}
	cfg.Backends.LlamaCpp = probeBackend(a, "success")
	delete(cfg.Backends.LlamaCpp.Environment, "LLAMA_API_KEY")
	cfg.Backends.LlamaCpp.Environment["SYNTHETIC_EXPECT_NO_KEY"] = "1"
	h := NewHandler(nil, nil, cfg, nil, nil)
	for _, endpoint := range []struct {
		name    string
		handler http.HandlerFunc
	}{{"version", h.LlamaServerVersionHandler()}, {"devices", h.LlamaServerListDevicesHandler()}, {"help", h.LlamaServerHelpHandler()}} {
		t.Run(endpoint.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			endpoint.handler(w, httptest.NewRequest("GET", "/api/v1/backends/llama-cpp/"+endpoint.name, nil))
			if w.Code != 200 {
				t.Fatalf("ambient LLAMA_API_KEY reached child: %d %s", w.Code, w.Body.String())
			}
			assertProbeNoLeaks(t, w.Body.String(), marker, a)
		})
	}
}

func TestConfiguredLlamaProbeRespectsOwnerAndLane(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	policy, err := resourcepolicy.Open("")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.AppConfig{ResourcePolicy: policy, N1Lane: &config.AdmissionDomain{}}
	cfg.Backends.LlamaCpp = probeBackend(a, "sleep")
	bind, ok := cfg.N1Lane.ClaimEngine()
	if !ok {
		t.Fatal("initial lane claim")
	}
	h := NewHandler(nil, nil, cfg, nil, nil)
	w := httptest.NewRecorder()
	h.LlamaServerVersionHandler()(w, httptest.NewRequest("GET", "/", nil))
	bind(nil)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "engine_owner_conflict") {
		t.Fatalf("occupied lane: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(a + ".calls"); !os.IsNotExist(err) {
		t.Fatal("occupied lane spawned a probe")
	}
	// Owner pause cancels a finite diagnostic already admitted, without resuming.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		h.LlamaServerVersionHandler()(w, httptest.NewRequest("GET", "/", nil).WithContext(ctx))
		done <- w
	}()
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := os.Stat(a + ".calls"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("probe did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	s := policy.Snapshot()
	if _, err := policy.Update(false, s.BootID, s.Revision); err != nil {
		t.Fatal(err)
	}
	select {
	case w = <-done:
	case <-ctx.Done():
		t.Fatal("owner pause did not cancel probe")
	}
	if w.Code != 408 || !strings.Contains(w.Body.String(), "probe_cancelled") {
		t.Fatalf("owner cancellation: %d %s", w.Code, w.Body.String())
	}
	if policy.Snapshot().AllowAI || policy.Active() != 0 {
		t.Fatal("probe resumed owner or leaked a permit")
	}
	bind, ok = cfg.N1Lane.ClaimEngine()
	if !ok {
		t.Fatal("probe did not release its owned tree/lane")
	}
	bind(nil)
	w = httptest.NewRecorder()
	h.LlamaServerVersionHandler()(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 409 || !strings.Contains(w.Body.String(), "ai_paused") {
		t.Fatalf("paused owner admitted probe: %d %s", w.Code, w.Body.String())
	}
	assertProbeNoLeaks(t, w.Body.String(), marker, a)
}

func TestConfiguredLlamaProbeOwnTimeout(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	cfg := config.AppConfig{}
	cfg.Backends.LlamaCpp = probeBackend(a, "sleep")
	h := NewHandler(nil, nil, cfg, nil, nil)
	w := httptest.NewRecorder()
	start := time.Now()
	h.LlamaServerVersionHandler()(w, httptest.NewRequest("GET", "/api/v1/backends/llama-cpp/version", nil))
	if w.Code != 504 || !strings.Contains(w.Body.String(), "probe_timeout") || time.Since(start) > instance.LlamaProbeTimeout+5*time.Second {
		t.Fatalf("timeout: %d %s", w.Code, w.Body.String())
	}
	assertProbeNoLeaks(t, w.Body.String(), marker, a)
}

func TestConfiguredEngineControlIdentityHTTP(t *testing.T) {
	a, marker := syntheticProbeExecutables(t)
	router, _, inst := p3HTTPFixtureConfigured(t, func(c *config.AppConfig, o *instance.Options) {
		c.Backends.LlamaCpp = probeBackend(a+" missing-global-not-used", "success")
		o.CommandOverride = `"` + a + `"`
		// Controlled launch forbids raw server arguments; diagnostic ignores them too.
		c.Backends.LlamaCpp.Args = nil
	})
	srv := httptest.NewServer(router)
	defer srv.Close()
	get := func(path string) instance.ControlSnapshot {
		r, _ := http.NewRequest("GET", srv.URL+path, nil)
		r.Header.Set("Authorization", "Bearer synthetic-management-key")
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		assertProbeNoLeaks(t, string(b), marker, a)
		var s instance.ControlSnapshot
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	path := "/api/v1/instances/protocol/control"
	before := get(path)
	if before.EngineIdentity != "llama.cpp/v1.0.0/"+instance.LlamaSourceCommit || before.EngineIdentitySource != "adaptation-baseline" || before.ObservedEngine.Status != "unknown" || before.ObservedEngine.Reason != "not_probed" {
		t.Fatalf("baseline/observation: %+v", before)
	}
	if _, err := os.Stat(a + ".calls"); !os.IsNotExist(err) {
		t.Fatal("ordinary control GET ran executable")
	}
	observed := get(path + "?probe_engine=true")
	if observed.ObservedEngine.Status != "observed" || observed.ObservedEngine.Source != "configured-executable" || observed.ObservedEngine.Build != "b12359" || observed.ObservedEngine.Commit != "b1b770d90" || observed.ObservedEngine.BaselineMatch != "match" || observed.ObservedEngine.ObservedAt == nil {
		t.Fatalf("observation: %+v", observed.ObservedEngine)
	}
	if observed.EngineIdentity != before.EngineIdentity || observed.BootID != before.BootID || observed.Revision != before.Revision || observed.State != "unknown" || !observed.RecoveryRequired || observed.Running || observed.ProcessGeneration != 0 || observed.ReadyToken != "" {
		t.Fatal("display probe mutated control semantics")
	}
	if get(path).ObservedEngine.Status != "observed" {
		t.Fatal("ordinary GET lost observation")
	}
	// A changed executable cannot inherit an old successful report.
	opts, _ := inst.GetOptions().Clone()
	opts.CommandOverride = a + " missing-new"
	m, err := inst.BeginControl(before.BootID, before.Revision, true, true)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := m.PrepareOptions(opts)
	if err != nil {
		m.Close()
		t.Fatal(err)
	}
	err = prepared.Commit()
	prepared.Close()
	m.Close()
	if err != nil {
		t.Fatal(err)
	}
	if get(path).ObservedEngine.Status != "unknown" {
		t.Fatal("changed command inherited observation")
	}
	failed := get(path + "?probe_engine=true")
	if failed.ObservedEngine.Status != "unknown" || failed.ObservedEngine.Reason != "probe_start_failed" || failed.EngineIdentity != before.EngineIdentity {
		t.Fatalf("failed observation: %+v", failed)
	}
}
