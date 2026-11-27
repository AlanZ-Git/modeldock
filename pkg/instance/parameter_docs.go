package instance

// ParameterDefinition augments the actual validator schema, not a second set of
// accepted types/ranges. Defaults describe delegation; they are not runtime facts.
type ParameterDefinition struct {
	Validation    ParameterCapability    `json:"validation"`
	NativeMapping NativeParameterMapping `json:"native_mapping"`
	Meaning       string                 `json:"meaning"`
	Unit          string                 `json:"unit"`
	Default       string                 `json:"default"`
	Omission      string                 `json:"omission"`
	Null          string                 `json:"null"`
	ExplicitZero  string                 `json:"explicit_zero"`
	EngineSupport []string               `json:"engine_support"`
	AllowedValues []int64                `json:"allowed_values,omitempty"`
	Constraints   string                 `json:"constraints,omitempty"`
}

type NativeParameterMapping struct {
	Format   string `json:"format"`
	Key      string `json:"key"`
	Encoding string `json:"encoding"`
}

func EngineParameterDefinitions(engine string) map[string]ParameterDefinition {
	if engine != "llama_cpp" && engine != "strata" {
		return nil
	}
	meanings := map[string][2]string{
		"context":          {"Maximum context/cache length per loaded model; Strata maps this to --max-tokens, not per-request generation length.", "tokens"},
		"gpu_layers":       {"Number of model layers requested for GPU offload; not proof of actual placement or memory fit.", "layers"},
		"threads":          {"CPU worker-thread count for the model.", "threads"},
		"batch":            {"Maximum logical prompt-processing batch size.", "tokens"},
		"ubatch":           {"Maximum physical prompt-processing micro-batch size.", "tokens"},
		"cache_ram":        {"Host RAM budget for the llama.cpp cache; not a whole-process RAM limit.", "MiB"},
		"kv_type_k":        {"Storage type/quantization for the key KV cache.", "storage type"},
		"kv_type_v":        {"Storage type/quantization for the value KV cache.", "storage type"},
		"flash_attention":  {"Explicitly enable or disable flash attention.", "boolean"},
		"tensor_split":     {"Relative tensor placement weights across visible devices.", "comma-separated integer weights"},
		"tensor_overrides": {"Restricted per-layer FFN tensor placement overrides, not arbitrary regex or command-line input.", "pattern=buffer list"},
		"pool_workers":     {"Strata native engine worker-pool size, not manager parallel inference slots.", "workers"},
		"kv_resident":      {"Strata resident KV-cache token capacity.", "tokens"},
		"prefill":          {"Strata native prefill policy and optional token threshold.", "policy[:tokens]"},
		"kv_grow":          {"Enable Strata native KV-cache growth.", "boolean"},
	}
	out := map[string]ParameterDefinition{}
	for name, spec := range EngineParameters(engine) {
		m := meanings[name]
		d := ParameterDefinition{Validation: spec, Meaning: m[0], Unit: m[1],
			Default:  "No manager-injected value; external engine/model default, not measured or guaranteed by this schema.",
			Omission: "In a complete load profile, no override is emitted; no inheritance from a previous profile. In a control PATCH only, omission preserves the existing override.",
			Null:     "Rejected; this parameter is not nullable.", ExplicitZero: "Rejected: zero is not this parameter's JSON type or is outside its range.", EngineSupport: []string{}}
		d.NativeMapping = NativeParameterMapping{Format: "llama.cpp preset INI", Key: spec.INI, Encoding: "Scalar value; strings unquoted; numeric zero preserved."}
		if name == "flash_attention" {
			d.NativeMapping.Encoding = "true writes on; false writes off. Never emits a JSON boolean literal to INI."
		}
		if engine == "strata" {
			d.NativeMapping = NativeParameterMapping{Format: "Strata pinned config args", Key: strataParameterFlags()[name], Encoding: "Replaces this native flag and value; never passes llama.cpp INI/argv."}
			if name == "kv_grow" {
				d.NativeMapping.Encoding = "true adds --kv-grow; false removes it, without a value argument. Omission retains the pinned config flag."
			}
			d.Default = "Retain the administrator-pinned native configuration argument when present; otherwise delegate to the external engine default (unknown here)."
		}
		if spec.Nullable {
			d.Null = "Clears the override; for a complete load profile this is equivalent to omission. Never emits the string null to the engine."
		}
		if spec.Type == "integer" && spec.Minimum == 0 {
			d.ExplicitZero = "Accepted and forwarded as numeric 0, never treated as omission; external engine zero semantics apply."
		}
		for _, supported := range []string{"llama_cpp", "strata"} {
			if _, ok := EngineParameters(supported)[name]; ok {
				d.EngineSupport = append(d.EngineSupport, supported)
			}
		}
		switch name {
		case "context":
			if engine == "llama_cpp" {
				d.ExplicitZero = "Accepted and forwarded as 0 (model/engine-selected context); not a promise of measured full-context capacity."
			} else {
				d.ExplicitZero += " Strata readiness still requires a positive observed cache_max_tokens; an engine rejection/zero observation cannot publish ready."
			}
		case "gpu_layers":
			d.ExplicitZero = "Accepted: explicitly request no GPU layer offload; not omission."
		case "threads":
			d.ExplicitZero = "Accepted: delegate CPU thread selection to the engine; not omission."
		case "batch", "ubatch":
			d.Constraints = "ubatch <= batch. Combination validation uses 512/2048 for omitted ubatch/batch; these are validation assumptions, not observed runtime defaults."
		case "kv_type_v":
			d.Constraints = "Quantized V cache requires explicit flash_attention=true in the final settings."
		case "tensor_split":
			d.Constraints = "2..16 canonical decimal integers, each 0..1048576, comma-separated; sum > 0. Numeric 0 is invalid; zero entries within a valid string are preserved."
		case "tensor_overrides":
			d.Constraints = "ValidateFitPlacement accepts only the four pinned fit FFN pattern templates, layer 0..999, CPU or CUDA0..CUDA15, unique patterns, <=1000 entries and <=32768 bytes; no generic regex/argv."
		case "kv_resident":
			d.AllowedValues = strataKVResidentValues()
		}
		out[name] = d
	}
	return out
}
