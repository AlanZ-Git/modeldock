package instance

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"llamactl/pkg/backends"
	"llamactl/pkg/config"
	"llamactl/pkg/resourcepolicy"
)

const LlamaProbeTimeout = 10 * time.Second

// ProbeLlamaCommand diagnoses the local configured backend, not an instance or
// a running process. Server/model arguments are deliberately not passed to a
// finite diagnostic. Docker is not silently replaced with a host PATH binary.
func ProbeLlamaCommand(ctx context.Context, cfg *config.AppConfig, flag string) (string, error) {
	opts := &Options{EnvironmentPolicy: "isolated", BackendOptions: backends.Options{BackendType: backends.BackendTypeLlamaCpp, LlamaServerOptions: &backends.LlamaServerOptions{}}}
	env := mergeChildEnvironment(os.Environ(), true, runtime.GOOS, cfg.Backends.LlamaCpp.Environment)
	return probeLlamaCommand(ctx, cfg, opts, env, cfg.ResourcePolicy, cfg.N1Lane, flag)
}

func probeLlamaCommand(ctx context.Context, cfg *config.AppConfig, opts *Options, env []string, policy *resourcepolicy.Gate, lane *config.AdmissionDomain, flag string) (string, error) {
	if flag != "--version" && flag != "--help" && flag != "--list-devices" {
		return "", controlError("probe_unsupported")
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		return "", controlError("probe_owned_tree_unsupported")
	}
	if opts.BackendOptions.BackendType != backends.BackendTypeLlamaCpp || opts.BackendOptions.IsDockerEnabled(&cfg.Backends, opts.DockerEnabled) {
		return "", controlError("probe_nonlocal_or_docker_unsupported")
	}
	if len(opts.Nodes) > 0 {
		if _, local := opts.Nodes[cfg.LocalNode]; !local {
			return "", controlError("probe_nonlocal_or_docker_unsupported")
		}
	}
	command, err := backends.NativeExecutable(opts.BackendOptions.GetCommand(&cfg.Backends, opts.DockerEnabled, opts.CommandOverride))
	if err != nil {
		return "", controlError("probe_command_invalid")
	}
	ctx, cancel := context.WithTimeout(ctx, LlamaProbeTimeout)
	defer cancel()
	permit, err := policy.Acquire()
	if err != nil {
		return "", err
	}
	defer permit.Close()
	permit.CancelOnPause()
	ctx, unbind := permit.BindContext(ctx)
	defer unbind()
	bindEngine, claimed := lane.ClaimEngine()
	if !claimed {
		return "", controlError("engine_owner_conflict")
	}
	defer bindEngine(nil)
	cmd := exec.Command(command, flag)
	cmd.Env = env
	out, logs, _, err := runFiniteCommand(ctx, cmd, "probe", func(cmd *exec.Cmd) (*ownedTree, error) {
		var tree *ownedTree
		err := permit.Spawn(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			var e error
			tree, e = startOwnedTree(cmd)
			if tree != nil {
				bindEngine(tree.done)
				tree.bindReleasePolicy(policy)
			}
			return e
		})
		return tree, err
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", controlError("probe_timeout")
		}
		if errors.Is(err, context.Canceled) {
			return "", controlError("probe_cancelled")
		}
		return "", err
	}
	return redactProbeOutput(string(out)+string(logs), command, env, cfg), nil
}

func redactProbeOutput(text, command string, env []string, cfg *config.AppConfig) string {
	// A diagnostic may echo its environment. Redact all nontrivial environment
	// values, and even short values for secret-bearing names, before returning it.
	values := []string{command}
	for _, entry := range append(os.Environ(), env...) {
		name, value, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		if len(value) >= 4 || strings.Contains(name, "KEY") || strings.Contains(name, "TOKEN") || strings.Contains(name, "SECRET") || strings.Contains(name, "PASSWORD") || strings.Contains(name, "AUTH") {
			values = append(values, value)
		}
	}
	values = append(values, cfg.Auth.ManagementKeys...)
	for _, node := range cfg.Nodes {
		values = append(values, node.APIKey)
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	var replacements []string
	seen := make(map[string]bool)
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			replacements = append(replacements, value, "[REDACTED]")
		}
	}
	// One pass: overlapping/short secrets must not repeatedly expand our marker.
	text = strings.NewReplacer(replacements...).Replace(text)
	text = strings.Map(func(r rune) rune {
		if (r < 32 && r != '\n' && r != '\t') || r == 127 {
			return -1
		}
		return r
	}, text)
	const limit = 128 << 10
	if len(text) > limit {
		return text[:limit-16] + "\n[TRUNCATED]\n"
	}
	return text
}

// ObservedEngine is a finite configured-executable report, never running-process
// attestation. It does not replace the historical adapter/recipe identity.
type ObservedEngine struct {
	Source        string     `json:"source"`
	Status        string     `json:"status"`
	Reason        string     `json:"reason"`
	Build         string     `json:"build,omitempty"`
	Commit        string     `json:"commit,omitempty"`
	BaselineMatch string     `json:"baseline_match"`
	ObservedAt    *time.Time `json:"observed_at,omitempty"`
}

var llamaVersionLine = regexp.MustCompile(`(?m)^(?:llama(?:\.cpp|-server) )?version:\s*b?([0-9]{1,9})\s+\(([a-fA-F0-9]{7,40})\)`)
var llamaReleaseVersionLine = regexp.MustCompile(`(?m)^(?:llama(?:\.cpp|-server) )?version:[ \t]+[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?[ \t]+\(build[ \t]+([0-9]{1,9}),[ \t]+commit[ \t]+([a-fA-F0-9]{7,40})\)[ \t]*\r?$`)

func parseObservedLlama(text string) ObservedEngine {
	out := ObservedEngine{Source: "configured-executable", Status: "unknown", Reason: "version_output_unrecognized", BaselineMatch: "unknown"}
	match := llamaReleaseVersionLine.FindStringSubmatch(text)
	if match == nil {
		match = llamaVersionLine.FindStringSubmatch(text)
	}
	if match == nil {
		return out
	}
	out.Build, out.Commit = "b"+match[1], strings.ToLower(match[2])
	out.Status, out.Reason, out.BaselineMatch = "observed", "reported_version_not_running_process_attestation", "match"
	if out.Build != LlamaReleaseBuild || !strings.HasPrefix(LlamaSourceCommit, out.Commit) {
		out.Status, out.Reason, out.BaselineMatch = "mismatch", "configured_executable_differs_from_adaptation_baseline", "mismatch"
	}
	return out
}

// ObserveConfiguredEngine is explicit opt-in I/O; normal control polling never
// spawns a diagnostic. Changing instance configuration invalidates this report.
func (i *Instance) ObserveConfiguredEngine(ctx context.Context) {
	opts := i.GetOptions()
	fingerprint := optionsFingerprint(opts)
	out := ObservedEngine{Source: "configured-executable", Status: "unsupported", Reason: "engine_probe_unsupported", BaselineMatch: "unknown"}
	if !i.IsStrata() && !i.IsRemote() {
		text, err := probeLlamaCommand(ctx, i.appConfig(), opts, i.childEnvironmentFor(opts), i.policy, i.lane, "--version")
		if err == nil {
			out = parseObservedLlama(text)
		} else {
			_, code, ok := AdmissionHTTPError(err)
			if !ok {
				code = "probe_failed"
			}
			out.Status, out.Reason = "unknown", code
			if strings.HasSuffix(code, "_unsupported") {
				out.Status = "unsupported"
			}
		}
	} else if i.IsRemote() {
		out.Reason = "probe_nonlocal_or_docker_unsupported"
	}
	now := time.Now().UTC()
	out.ObservedAt = &now
	i.admission.mu.Lock()
	defer i.admission.mu.Unlock()
	if optionsFingerprint(i.GetOptions()) == fingerprint {
		i.control.observedEngine = &out
		i.control.observedFingerprint = fingerprint
	}
}
