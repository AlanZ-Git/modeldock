// Explicit local acceptance harness: real product HTTP/UI/SQLite/controllers,
// SYNTHETIC engine subprocesses and resource observations. Never a deployment.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"llamactl/pkg/config"
	"llamactl/pkg/database"
	"llamactl/pkg/instance"
	"llamactl/pkg/manager"
	"llamactl/pkg/models"
	"llamactl/pkg/resources"
	"llamactl/pkg/server"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func digest(path string) string {
	b, e := os.ReadFile(path)
	must(e)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
func write(path string, v any) {
	b, e := json.MarshalIndent(v, "", "  ")
	must(e)
	must(os.WriteFile(path, b, 0600))
}
func gguf() []byte {
	var b bytes.Buffer
	put := func(v any) { must(binary.Write(&b, binary.LittleEndian, v)) }
	str := func(s string) { put(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	put(uint32(3))
	put(uint64(1))
	put(uint64(1))
	str("general.architecture")
	put(uint32(8))
	str("llama")
	str("weight")
	put(uint32(1))
	put(uint64(1))
	put(uint32(0))
	put(uint64(0))
	for b.Len()%32 != 0 {
		b.WriteByte(0)
	}
	put(float32(1))
	return b.Bytes()
}
func main() {
	resume := flag.Bool("resume", false, "resume only this harness's previously created synthetic state after normal exit")
	state := flag.String("state", "", "NEW private state directory (or --resume synthetic state)")
	listen := flag.String("listen", "127.0.0.1:0", "loopback HTTP address")
	script := flag.String("engine-script", "tools/synthetic/engine.py", "reviewed synthetic engine script")
	flag.Parse()
	if *state == "" {
		log.Fatal("--state is required")
	}
	host, _, err := net.SplitHostPort(*listen)
	must(err)
	if host != "127.0.0.1" {
		log.Fatal("synthetic harness binds IPv4 loopback only")
	}
	root, err := filepath.Abs(*state)
	must(err)
	var previous struct {
		Proof      string `json:"proof"`
		EnginePort int    `json:"engine_port"`
	}
	if *resume {
		b, e := os.ReadFile(filepath.Join(root, "acceptance.json"))
		must(e)
		must(json.Unmarshal(b, &previous))
		if previous.Proof != "SYNTHETIC/no GPU/no business quality" {
			log.Fatal("not a synthetic harness state")
		}
	} else {
		must(os.Mkdir(root, 0700))
		for _, d := range []string{"models", "instances", "logs", "cache"} {
			must(os.Mkdir(filepath.Join(root, d), 0700))
		}
	}
	python, err := exec.LookPath("python3")
	must(err)
	python, err = filepath.Abs(python)
	must(err)
	engine, err := filepath.Abs(*script)
	must(err)
	data, err := os.ReadFile(engine)
	must(err)
	llmfit := filepath.Join(root, "synthetic-llmfit")
	if !*resume {
		must(os.WriteFile(llmfit, data, 0700))
	}
	model := filepath.Join(root, "models", "SYNTHETIC.gguf")
	if !*resume {
		must(os.WriteFile(model, gguf(), 0600))
	}
	runConfig := filepath.Join(root, "approved-strata.json")
	if !*resume {
		write(runConfig, map[string]any{"exe": python, "args": []string{"--model", model}, "model_name": "SYNTHETIC-approved", "backend": "cuda"})
	}
	pin := config.StrataModel{Config: runConfig, ConfigSHA256: digest(runConfig), EngineSHA256: digest(python), ModelName: "SYNTHETIC-approved", EngineVersion: "SYNTHETIC-strata-engine-v1"}
	secret := make([]byte, 32)
	_, err = rand.Read(secret)
	must(err)
	key := hex.EncodeToString(secret)
	keyFile := filepath.Join(root, "management-key")
	if *resume {
		b, e := os.ReadFile(keyFile)
		must(e)
		key = string(b)
	} else {
		must(os.WriteFile(keyFile, []byte(key), 0600))
	}
	cfg := &config.AppConfig{DataDir: root, Version: "ModelDock-r4-SYNTHETIC"}
	cfg.ConfigPath = filepath.Join(root, "synthetic-config.yaml")
	if !*resume {
		must(os.WriteFile(cfg.ConfigPath, []byte("# SYNTHETIC deletion-guard fixture ONLY\nload_profiles:\n  admin_pin: \"0042\"\n"), 0600))
	}
	syntheticUUID := "GPU-00000000-0000-0000-0000-000000000000"
	cfg.GPU.DeviceUUIDs = []string{syntheticUUID}
	cfg.Server.Host = "127.0.0.1"
	cfg.Instances.InstancesDir = filepath.Join(root, "instances")
	cfg.Instances.LogsDir = filepath.Join(root, "logs")
	cfg.Instances.PortRange = [2]int{1024, 65535}
	cfg.Instances.MaxInstances = -1
	cfg.Instances.MaxRunningInstances = -1
	cfg.Auth.RequireManagementAuth = true
	cfg.Auth.RequireInferenceAuth = true
	cfg.Auth.ManagementKeys = []string{key}
	cfg.Backends.LlamaCpp = config.BackendSettings{Command: llmfit, CacheDir: filepath.Join(root, "cache")}
	cfg.Backends.Custom = map[string]config.BackendSettings{"strata": {Command: python, SHA256: digest(python), Args: []string{engine}, Environment: map[string]string{"CUDA_DEVICE_ORDER": "PCI_BUS_ID", "CUDA_VISIBLE_DEVICES": "0"}}}
	cfg.N1 = config.N1Config{Instance: "router", Roots: map[string]string{"synthetic": filepath.Join(root, "models")}, EngineIdentity: "SYNTHETIC-llama-engine", StrataModels: map[string]config.StrataModel{}, LLMFit: config.LLMFitConfig{Command: llmfit, SHA256: digest(llmfit)}}
	db, err := database.Open(&database.Config{Path: filepath.Join(root, "synthetic.db")})
	must(err)
	defer db.Close()
	must(database.RunMigrations(db))
	port, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	enginePort := port.Addr().(*net.TCPAddr).Port
	must(port.Close())
	if *resume {
		enginePort = previous.EnginePort
	}
	var opts instance.Options
	must(json.Unmarshal([]byte(`{"controlled":true,"environment_policy":"isolated","backend_type":"llama_cpp","backend_options":{"no_models_autoload":true,"models_max":1}}`), &opts))
	opts.Control = &instance.ControlConfig{Models: map[string]instance.ControlModel{"SYNTHETIC-alpha": {Path: model, Strata: &pin}}}
	opts.Environment = map[string]string{"CUDA_DEVICE_ORDER": "PCI_BUS_ID", "CUDA_VISIBLE_DEVICES": "0"}
	opts.BackendOptions.SetPort(enginePort)
	descriptor, err := instance.NewDescriptor("router", cfg, &opts, nil)
	must(err)
	if !*resume {
		must(db.Save(descriptor))
	}
	collect := func(context.Context) resources.Reading {
		now := time.Now()
		free := resources.Metric{Available: true, Value: resources.Number(8 << 30), Unit: "bytes", SampledAt: &now, Source: "SYNTHETIC/available", Scope: "whole_device"}
		return resources.Reading{System: resources.SystemReading{At: now, Source: "SYNTHETIC/available", Logical: 8, Physical: 4, CPUValid: true, Total: uint64(now.UnixMilli()), Idle: uint64(now.UnixMilli() / 2), MemoryValid: true, MemoryTotal: 64 << 30, MemoryAvailable: 48 << 30}, GPU: resources.GPU{Available: true, Source: "SYNTHETIC/available", Scope: "whole_device", SampledAt: &now, Devices: []resources.Device{{Index: 0, UUID: syntheticUUID, Name: "SYNTHETIC GPU fixture (not hardware)", PCIBusID: "00000000:00:00.0", MemoryFree: free, MemoryUsed: resources.Metric{Available: true, Value: resources.Number(2 << 30), Unit: "bytes", SampledAt: &now, Source: "SYNTHETIC/available", Scope: "whole_device"}}}}, ProcessCoverage: "SYNTHETIC/not_OS_measurement"}
	}
	im := manager.NewWithResourceCollector(cfg, db, collect)
	defer im.Shutdown()
	inst, err := im.GetInstance("router")
	must(err)
	s := inst.ControlSnapshot()
	_, err = im.(manager.ControlManager).RecoverControl(context.Background(), "router", s.BootID, s.Revision)
	must(err)
	call := func(path string, body map[string]any) map[string]any {
		b, e := json.Marshal(body)
		must(e)
		_, v, e := im.(manager.N1Manager).N1Request(context.Background(), "router", "synthetic-bootstrap", true, "POST", path, nil, b)
		must(e)
		b, e = json.Marshal(v)
		must(e)
		var out map[string]any
		must(json.Unmarshal(b, &out))
		return out
	}
	envelope := func(id string) map[string]any {
		s := inst.ControlSnapshot()
		return map[string]any{"boot_id": s.BootID, "expected_revision": s.Revision, "idempotency_key": id}
	}
	scan := call("inventory/scans", map[string]any{"root_id": "synthetic", "filename": "SYNTHETIC.gguf"})
	candidate := scan["candidates"].([]any)[0].(map[string]any)
	req := envelope("synthetic-verify")
	req["scan_id"] = scan["scan_id"]
	req["candidate_id"] = candidate["candidate_id"]
	artifact := call("inventory/verify", req)
	id := artifact["artifact_id"].(string)
	manifest := artifact["manifest_digest"].(string)
	cfg.N1.StrataModels[manifest] = pin
	if !*resume {
		req = envelope("synthetic-register")
		req["artifact_id"] = id
		call("inventory/register", req)
	}
	ln, err := net.Listen("tcp", *listen)
	must(err)
	origin := "http://" + ln.Addr().String()
	write(filepath.Join(root, "acceptance.json"), map[string]any{"origin": origin, "credential_file": keyFile, "instance": "router", "artifact_id": id, "artifact_manifest_digest": manifest, "proof": "SYNTHETIC/no GPU/no business quality", "engine_port": enginePort})
	mm := models.NewManager(cfg.Backends.LlamaCpp.CacheDir, 15*time.Second, cfg.Version)
	defer mm.Close()
	stopped := make(chan os.Signal, 1)
	handler := server.NewHandler(im, mm, *cfg, db, nil)
	handler.SetShutdown(func() {
		select {
		case stopped <- os.Interrupt:
		default:
		}
	})
	srv := &http.Server{Handler: server.SetupRouter(handler), ReadHeaderTimeout: 5 * time.Second}
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stopped
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	fmt.Printf("SYNTHETIC actual product HTTP/UI: %s\nPrivate credential source and fixture identities: %s\nCtrl-C stops this harness and its owned engines. No real GPU/model measurements.\n", origin, filepath.Join(root, "acceptance.json"))
	if err = srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Print(err)
	}
}
