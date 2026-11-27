package instance

import (
	"context"
	"strings"
	"testing"

	"llamactl/pkg/config"
)

func TestObservedLlamaVersion(t *testing.T) {
	for _, tc := range []struct{ text, status, build, commit, match string }{
		{"version: 12359 (b1b770d90)\nbuilt with synthetic compiler", "observed", "b12359", "b1b770d90", "match"},
		{"version: 1.0.0-dev (build 12359, commit b1b770d90)\r\nbuilt with MSVC for Windows x86_64", "observed", "b12359", "b1b770d90", "match"},
		{"llama.cpp version: 1.0.0 (build 12359, commit " + LlamaSourceCommit + ")", "observed", "b12359", LlamaSourceCommit, "match"},
		{"version: 1.1.0-dev (build 12360, commit deadbee)", "mismatch", "b12360", "deadbee", "mismatch"},
		{"version: 1.0.0-dev (build 12359, commit deadbee)", "mismatch", "b12359", "deadbee", "mismatch"},
		{"version: 1.0.0-dev (build unknown, commit b1b770d90)", "unknown", "", "", "unknown"},
		{"version: 1.0.0-dev (build 12359, commit b1)", "unknown", "", "", "unknown"},
		{"version: 1.0.0-dev (build 12359, commit b1b770d90)garbage", "unknown", "", "", "unknown"},
		{"version: b12359 (" + LlamaSourceCommit + ")", "observed", "b12359", LlamaSourceCommit, "match"},
		{"version: 11717 (848bbda90)\n", "mismatch", "b11717", "848bbda90", "mismatch"},
		{"version: 12359 (deadbee)\n", "mismatch", "b12359", "deadbee", "mismatch"},
		{"SYNTHETIC version unknown runtime CUDA 13.5", "unknown", "", "", "unknown"},
		{"version: 12359 (b1)\n", "unknown", "", "", "unknown"},
	} {
		got := parseObservedLlama(tc.text)
		if got.Source != "configured-executable" || got.Status != tc.status || got.Build != tc.build || got.Commit != tc.commit || got.BaselineMatch != tc.match {
			t.Fatalf("%q: %+v", tc.text, got)
		}
	}
}

func TestLlamaProbeRejectsUnsupportedWithoutExecuting(t *testing.T) {
	cfg, opts := policyFixture(t, "inherit")
	for _, kind := range []string{"remote", "docker", "other-backend", "flag"} {
		t.Run(kind, func(t *testing.T) {
			o, _ := opts.Clone()
			flag := "--version"
			switch kind {
			case "remote":
				o.Nodes = map[string]struct{}{"nonlocal-synthetic": {}}
			case "docker":
				enabled := true
				o.DockerEnabled = &enabled
				cfg.Backends.LlamaCpp.Docker = &config.DockerSettings{}
			case "other-backend":
				o.BackendOptions.BackendType = "custom"
			case "flag":
				flag = "--model"
			}
			text, err := probeLlamaCommand(context.Background(), cfg, o, nil, nil, nil, flag)
			if err == nil || text != "" || !strings.Contains(err.Error(), "unsupported") {
				t.Fatalf("unsupported: %q %v", text, err)
			}
		})
	}
}

func TestLlamaProbeRedactsEnvironmentAndCredentials(t *testing.T) {
	cfg := &config.AppConfig{}
	cfg.Auth.ManagementKeys = []string{"synthetic-management-secret"}
	cfg.Nodes = map[string]config.NodeConfig{"synthetic": {APIKey: "synthetic-node-secret"}}
	text := redactProbeOutput("version: 12359 (b1b770d90)\nsynthetic-management-secret synthetic-node-secret runtime-secret Q /private/engine\x1b[31m", "/private/engine", []string{"RUNTIME=runtime-secret", "API_KEY=Q"}, cfg)
	for _, secret := range []string{"synthetic-management-secret", "synthetic-node-secret", "runtime-secret", " Q ", "/private/engine", "\x1b"} {
		if strings.Contains(text, secret) {
			t.Fatalf("leaked %q", secret)
		}
	}
	if !strings.Contains(text, "version: 12359 (b1b770d90)") {
		t.Fatal("version destroyed")
	}
}

func TestLlamaProbeRedactedOutputStaysBounded(t *testing.T) {
	text := redactProbeOutput(strings.Repeat("Q", 128<<10), "synthetic-engine", []string{"API_KEY=Q"}, &config.AppConfig{})
	if len(text) > 128<<10 || strings.Contains(text, "Q") || !strings.HasSuffix(text, "\n[TRUNCATED]\n") {
		t.Fatalf("redaction expansion not bounded: %d bytes", len(text))
	}
}

func TestLlamaProbeRedactionDoesNotReprocessMarkers(t *testing.T) {
	text := redactProbeOutput("R", "synthetic-engine", []string{"API_KEY=R", "AUTH_TOKEN=R", "PASSWORD=D"}, &config.AppConfig{})
	if text != "[REDACTED]" {
		t.Fatalf("recursive redaction marker: %q", text)
	}
}

func TestNormalLaunchQuotedExecutable(t *testing.T) {
	cfg, opts := policyFixture(t, "isolated")
	cfg.Backends.LlamaCpp.Command = `"C:\Synthetic Engine A\llama-server.exe"`
	inst := New("quoted", cfg, opts, nil)
	cmd, err := inst.process.buildCommand()
	if err != nil || cmd.Args[0] != `C:\Synthetic Engine A\llama-server.exe` {
		t.Fatalf("normal launch parser: %v %v", cmd, err)
	}
}
