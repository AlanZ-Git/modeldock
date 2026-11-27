package instance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"llamactl/pkg/backends"
)

const StrataCommit = "64524fb9fc82222ddce554c0643b64f056ec8366"
const StrataIdentity = "strata/v0.2.16/" + StrataCommit

func EngineName(engine string) string {
	if engine == "" {
		return "llama_cpp"
	}
	return engine
}
func (i *Instance) IsStrata() bool {
	o := i.GetOptions()
	return o.Control != nil && o.Control.Engine == "strata"
}

// VerifyPinnedFile never searches PATH. The administrator owns installation and
// the complete runtime; a digest is a local pin, not remote attestation.
func VerifyPinnedFile(path, digest string) error {
	if !filepath.IsAbs(path) || len(digest) != 64 {
		return fmt.Errorf("executable_pin_required")
	}
	expected, err := hex.DecodeString(digest)
	if err != nil {
		return fmt.Errorf("invalid_executable_pin")
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("pinned_file_unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<20 {
		return fmt.Errorf("pinned_file_unavailable")
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return fmt.Errorf("pinned_file_unavailable")
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), hex.EncodeToString(expected)) {
		return fmt.Errorf("pinned_file_changed")
	}
	return nil
}

func EngineParameters(engine string) map[string]ParameterCapability {
	out := ControlParameters()
	for k, v := range out {
		strata := k == "context" || k == "pool_workers" || k == "kv_resident" || k == "prefill" || k == "kv_grow"
		if EngineName(engine) == "strata" && !strata || EngineName(engine) != "strata" && v.INI == "" {
			delete(out, k)
		}
	}
	return out
}
func validateEngineParameters(engine string, params map[string]json.RawMessage) error {
	if EngineName(engine) != "llama_cpp" && engine != "strata" {
		return fmt.Errorf("unsupported_engine")
	}
	schema := EngineParameters(engine)
	for k, v := range params {
		if _, ok := schema[k]; !ok && string(v) != "null" {
			return fmt.Errorf("parameter_not_supported_by_engine: %s", k)
		}
	}
	if engine == "strata" {
		if v := string(params["kv_resident"]); v != "" {
			allowed := false
			for _, n := range strataKVResidentValues() {
				allowed = allowed || v == strconv.FormatInt(n, 10)
			}
			if !allowed {
				return fmt.Errorf("unsupported kv_resident")
			}
		}
	}
	return nil
}

func strataKVResidentValues() []int64 { return []int64{32768, 49152, 65536} }

func strataParameterFlags() map[string]string {
	return map[string]string{"context": "--max-tokens", "pool_workers": "--pool-workers", "kv_resident": "--kv-resident", "prefill": "--prefill", "kv_grow": "--kv-grow"}
}

// SelectEngine changes only a detached candidate. The same instance, port,
// maintenance gate, revision, owner latch and owned tree remain authoritative.
func (i *Instance) SelectEngine(opts *Options, engine string) error {
	engine = EngineName(engine)
	if engine != "llama_cpp" && engine != "strata" {
		return controlError("unsupported_engine")
	}
	opts.Control.Engine = engine
	opts.PresetIni = nil
	if engine == "strata" {
		model := opts.Control.Models[opts.Control.Target]
		if model.Strata == nil {
			return controlError("strata_model_not_approved")
		}
		settings := i.globalBackendSettings.Custom["strata"]
		if err := VerifyPinnedFile(settings.Command, settings.SHA256); err != nil {
			return controlError("strata_executable_unavailable")
		}
		if _, err := strataConfig(model, opts.Control.Target); err != nil {
			return err
		}
	}
	return opts.ValidateControlled(i.appConfig())
}

func (i *Instance) EngineCandidate(model, engine string, patch map[string]json.RawMessage) (*Options, error) {
	opts, err := i.GetOptions().Clone()
	if err != nil {
		return nil, err
	}
	if opts.Control == nil {
		return nil, controlError("control_not_enabled")
	}
	m, ok := opts.Control.Models[model]
	if !ok {
		return nil, controlError("model_not_found")
	}
	if EngineName(opts.Control.Engine) != EngineName(engine) {
		m.Parameters = map[string]json.RawMessage{}
	}
	if m.Parameters == nil {
		m.Parameters = map[string]json.RawMessage{}
	}
	for k, v := range patch {
		if string(v) == "null" {
			delete(m.Parameters, k)
		} else {
			m.Parameters[k] = v
		}
	}
	opts.Control.Models[model] = m
	opts.Control.Target = model
	opts.ActiveRecipe = nil
	opts.DeploymentDigest = ""
	if err = i.SelectEngine(opts, engine); err != nil {
		return nil, err
	}
	return opts, nil
}

func strataConfig(model ControlModel, alias string) (map[string]any, error) {
	pin := model.Strata
	if pin == nil || model.Projector != "" || pin.EngineVersion == "" || len(pin.EngineVersion) > 256 || pin.ModelName == "" || len(pin.ModelName) > 256 {
		return nil, controlError("strata_model_not_approved")
	}
	if err := VerifyPinnedFile(pin.Config, pin.ConfigSHA256); err != nil {
		return nil, controlError("strata_configuration_changed")
	}
	f, err := os.Open(pin.Config)
	if err != nil {
		return nil, controlError("strata_configuration_invalid")
	}
	b, err := io.ReadAll(io.LimitReader(f, 65537))
	f.Close()
	if err != nil || len(b) > 65536 {
		return nil, controlError("strata_configuration_invalid")
	}
	if !filepath.IsAbs(model.Path) {
		return nil, controlError("strata_artifact_mismatch")
	}
	info, err := os.Stat(model.Path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, controlError("strata_artifact_mismatch")
	}
	// Deliberately narrow: no hooks, tools, profile overlays, component downloads,
	// replicas, split service or independent lifecycle authority from the run config.
	fields, err := ControlObject(b, "exe", "args", "cwd", "tokenizer", "model_name", "arch", "backend")
	if err != nil {
		return nil, controlError("strata_configuration_invalid")
	}
	var cfg map[string]any
	if json.Unmarshal(b, &cfg) != nil {
		return nil, controlError("strata_configuration_invalid")
	}
	var exe, name string
	var args []string
	if json.Unmarshal(fields["exe"], &exe) != nil || json.Unmarshal(fields["args"], &args) != nil || json.Unmarshal(fields["model_name"], &name) != nil || name != pin.ModelName {
		return nil, controlError("strata_configuration_invalid")
	}
	if err := VerifyPinnedFile(exe, pin.EngineSHA256); err != nil {
		return nil, controlError("strata_engine_changed")
	}
	// This first adapter supports inventoried GGUF --model configurations, not
	// unverified directories, download references or a second model hidden in argv.
	count := 0
	for n, arg := range args {
		if arg == "--model" {
			count++
			if n+1 >= len(args) || filepath.Clean(args[n+1]) != filepath.Clean(model.Path) {
				return nil, controlError("strata_artifact_mismatch")
			}
		}
		if strings.HasPrefix(arg, "--model=") || arg == "--model-dir" || arg == "--mtp" || arg == "--draft-model" {
			return nil, controlError("strata_configuration_invalid")
		}
	}
	if count != 1 {
		return nil, controlError("strata_artifact_mismatch")
	}
	flags := strataParameterFlags()
	keys := make([]string, 0, len(model.Parameters))
	for key := range model.Parameters {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		flag := flags[key]
		if flag == "" {
			return nil, controlError("unsupported_parameter")
		}
		next := []string{}
		for n := 0; n < len(args); n++ {
			if args[n] == flag || strings.HasPrefix(args[n], flag+"=") {
				if args[n] == flag && flag != "--kv-grow" && n+1 < len(args) {
					n++
				}
				continue
			}
			next = append(next, args[n])
		}
		raw := model.Parameters[key]
		if string(raw) != "null" {
			if key == "kv_grow" {
				if string(raw) == "true" {
					next = append(next, flag)
				}
			} else {
				value := string(raw)
				if len(value) > 0 && value[0] == '"' {
					_ = json.Unmarshal(raw, &value)
				}
				next = append(next, flag, value)
			}
		}
		args = next
	}
	cfg["args"], cfg["model_name"] = args, alias
	cfg["fit_max_tokens"], cfg["idle_unload"], cfg["parallel"], cfg["offline"] = false, 0, 1, true
	return cfg, nil
}

func (p *process) buildStrataCommand() (*exec.Cmd, error) {
	i := p.instance
	o := i.GetOptions()
	settings := i.globalBackendSettings.Custom["strata"]
	if err := VerifyPinnedFile(settings.Command, settings.SHA256); err != nil {
		return nil, err
	}
	cfg, err := strataConfig(o.Control.Models[o.Control.Target], o.Control.Target)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(i.globalInstanceSettings.InstancesDir, i.Name, "strata-run.json")
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		return nil, err
	}
	// Reuse the foreground custom-command seam; these are local fixed prefix
	// arguments only (e.g. python -m serve.server), never remotely supplied argv.
	for _, a := range settings.Args {
		if strings.ContainsAny(a, "{}") || strings.HasPrefix(a, "--") {
			return nil, fmt.Errorf("strata prefix must not override fixed serve flags")
		}
	}
	custom := backends.CustomServerOptions{Port: i.GetPort(), Model: o.Control.Target, Args: append(append([]string{}, settings.Args...), "--engine", "strata", "--config", path, "--host", "127.0.0.1", "--port", strconv.Itoa(i.GetPort()), "--lazy", "--offline", "--no-fit-max-tokens", "--parallel", "1")}
	if key := i.backendAPIKey(o); key != "" {
		custom.Args = append(custom.Args, "--api-key", key)
	} else {
		custom.Args = append(custom.Args, "--no-api-key")
	}
	cmd := exec.Command(settings.Command, custom.BuildCommandArgs()...)
	cmd.Env = i.childEnvironment()
	return cmd, nil
}

type strataStatus struct {
	Engine      string `json:"engine"`
	Service     string `json:"service"`
	Model       string `json:"model"`
	Loaded      *bool  `json:"loaded"`
	Context     *int64 `json:"cache_max_tokens"`
	Concurrency struct {
		Serving int `json:"serving"`
	} `json:"concurrency"`
}

func (m *Maintenance) strataStatus(ctx context.Context, model string, loaded bool) (*strataStatus, error) {
	b, err := m.RouterRequest(ctx, "GET", "/v1/status", "")
	if err != nil {
		return nil, err
	}
	var s strataStatus
	pin := m.instance.GetOptions().Control.Models[model].Strata
	if pin == nil || pin.EngineVersion == "" {
		return nil, controlError("strata_model_not_approved")
	}
	if json.Unmarshal(b, &s) != nil || (loaded && s.Engine != pin.EngineVersion) || (!loaded && s.Engine != "" && s.Engine != pin.EngineVersion) || s.Service != "strata" || s.Model != model || s.Loaded == nil || *s.Loaded != loaded || s.Concurrency.Serving != 1 {
		return nil, controlError("strata_identity_or_state_mismatch")
	}
	return &s, nil
}
func (m *Maintenance) probeStrata(ctx context.Context, model string) error {
	s, err := m.strataStatus(ctx, model, true)
	if err != nil {
		return err
	}
	if s.Context == nil || *s.Context < 1 {
		return controlError("actual_context_mismatch")
	}
	var requested int64
	_ = json.Unmarshal(m.instance.GetOptions().Control.Models[model].Parameters["context"], &requested)
	if requested > 0 && *s.Context != requested {
		return controlError("actual_context_mismatch")
	}
	return nil
}
