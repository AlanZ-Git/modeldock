package server

import (
	"crypto/sha256"
	"fmt"
	"io"
	"llamactl/pkg/config"
	"llamactl/pkg/database"
	"llamactl/pkg/manager"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func createOriginFixture(t *testing.T) (http.Handler, manager.InstanceManager) {
	t.Helper()
	root := t.TempDir()
	cfg := config.AppConfig{DataDir: root}
	cfg.Instances.InstancesDir = filepath.Join(root, "instances")
	cfg.Instances.LogsDir = filepath.Join(root, "logs")
	cfg.Instances.PortRange = [2]int{18000, 18020}
	cfg.Instances.MaxInstances = -1
	cfg.Auth.RequireManagementAuth = true
	cfg.Auth.RequireInferenceAuth = true
	cfg.Auth.ManagementKeys = []string{"synthetic-management-key"}
	cfg.Server.AllowedOrigins = []string{"http://localhost:8080"}
	db, err := database.Open(&database.Config{Path: filepath.Join(root, "synthetic.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	im := manager.New(&cfg, db)
	t.Cleanup(im.Shutdown)
	return SetupRouter(NewHandler(im, nil, cfg, db, nil)), im
}

// Use a real loopback HTTP server and a fresh isolated SQLite fixture per
// request, so the Origin pair has identical auth, bytes, URL and initial state.
func TestCreateInstanceOriginAndWindowsJSON(t *testing.T) {
	const valid = `{"controlled":true,"environment_policy":"isolated","backend_type":"llama_cpp","backend_options":{"port":18002,"no_models_autoload":true,"models_max":1},"control":{"engine":"llama_cpp","models":{"alpha":{"path":"D:\\Models\\synthetic.gguf"}}}}`
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"escaped-windows-path", valid, 201},
		{"forward-slash-path", strings.ReplaceAll(valid, `D:\\Models\\synthetic.gguf`, `D:/Models/synthetic.gguf`), 201},
		{"unescaped-windows-path", strings.ReplaceAll(valid, `D:\\Models\\synthetic.gguf`, `D:\Models\synthetic.gguf`), 400},
		{"models-engine-is-not-model-object", strings.Replace(valid, `"models":{"alpha"`, `"models":{"engine":"llama_cpp","alpha"`, 1), 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var previous string
			var current atomic.Value
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { current.Load().(http.Handler).ServeHTTP(w, r) }))
			defer srv.Close()
			for n, origin := range []string{"", "http://localhost:8080"} {
				t.Run(fmt.Sprintf("origin-%d", n), func(t *testing.T) {
					router, im := createOriginFixture(t)
					current.Store(router)
					call := func(method, path, body, key string) (int, string) {
						t.Helper()
						r, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
						if err != nil {
							t.Fatal(err)
						}
						r.Header.Set("Authorization", "Bearer "+key)
						r.Header.Set("Content-Type", "application/json")
						if origin != "" {
							r.Header.Set("Origin", origin)
						}
						resp, err := srv.Client().Do(r)
						if err != nil {
							t.Fatal(err)
						}
						defer resp.Body.Close()
						data, err := io.ReadAll(resp.Body)
						if err != nil {
							t.Fatal(err)
						}
						return resp.StatusCode, string(data)
					}
					code, body := call("POST", "/api/v1/instances/created", tc.body, "wrong-synthetic-key")
					if code != 401 {
						t.Fatalf("auth bypass: %d %s", code, body)
					}
					code, body = call("POST", "/api/v1/instances/created", tc.body, "synthetic-management-key")
					t.Logf("Origin=%q request_sha256=%x status=%d", origin, sha256.Sum256([]byte(tc.body)), code)
					if code != tc.status {
						t.Fatalf("%d %s", code, body)
					}
					if code == 400 {
						if !strings.Contains(body, "Invalid request body") {
							t.Fatal(body)
						}
						if n == 0 {
							previous = body
						} else if body != previous {
							t.Fatalf("Origin changed rejection: %s vs %s", previous, body)
						}
					}
					readCode, readBody := call("GET", "/api/v1/instances/created", "", "synthetic-management-key")
					if code == 201 {
						if readCode != 200 {
							t.Fatalf("readback: %d %s", readCode, readBody)
						}
						inst, err := im.GetInstance("created")
						if err != nil {
							t.Fatal(err)
						}
						if inst.IsRunning() {
							t.Fatal("create spawned an engine")
						}
						want := `D:\Models\synthetic.gguf`
						if tc.name == "forward-slash-path" {
							want = "D:/Models/synthetic.gguf"
						}
						if got := inst.GetOptions().Control.Models["alpha"].Path; got != want {
							t.Fatalf("path roundtrip: %q", got)
						}
					} else if readCode != 404 {
						t.Fatalf("invalid request persisted instance: %d %s", readCode, readBody)
					}
				})
			}
		})
	}
}
