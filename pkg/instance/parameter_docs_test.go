package instance

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestEngineParameterDefinitionsFollowValidation(t *testing.T) {
	for _, engine := range []string{"llama_cpp", "strata"} {
		docs := EngineParameterDefinitions(engine)
		schema := EngineParameters(engine)
		if len(docs) != len(schema) {
			t.Fatal("documentation schema drift", engine)
		}
		for key, spec := range schema {
			d := docs[key]
			if !reflect.DeepEqual(spec, d.Validation) || d.Meaning == "" || d.Unit == "" || d.Default == "" || d.Omission == "" || d.Null == "" || d.ExplicitZero == "" {
				t.Fatalf("undocumented validation %s.%s: %+v", engine, key, d)
			}
			wantKey := spec.INI
			if engine == "strata" {
				wantKey = strataParameterFlags()[key]
			}
			if d.NativeMapping.Key != wantKey || wantKey == "" || d.NativeMapping.Encoding == "" || d.NativeMapping.Format == "" {
				t.Fatal("native mapping drift", engine, key, d.NativeMapping)
			}
			_, err := NormalizeControlPatch([]byte(`{"` + key + `":null}`))
			if (err == nil) != spec.Nullable {
				t.Fatal("documented null behavior differs", key, err)
			}
			_, err = NormalizeControlPatch([]byte(`{"` + key + `":0}`))
			if (err == nil) != (spec.Type == "integer" && spec.Minimum == 0) {
				t.Fatal("documented explicit0 behavior differs", key, err)
			}
		}
	}
	for _, invalid := range []string{"", "llama.cpp", "llama-cpp", "vllm"} {
		if EngineParameterDefinitions(invalid) != nil {
			t.Fatal("guessed unsupported engine", invalid)
		}
	}
	native := EngineParameterDefinitions("llama_cpp")["flash_attention"].NativeMapping
	for input, output := range map[string]string{"true": "on", "false": "off"} {
		opts := Options{Controlled: true, Control: &ControlConfig{Engine: "llama_cpp", Target: "synthetic", Models: map[string]ControlModel{
			"synthetic": {Path: "synthetic.gguf", Parameters: map[string]json.RawMessage{"flash_attention": json.RawMessage(input)}},
		}}}
		if err := opts.validateControlConfig(nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(native.Encoding, input+" writes "+output) || !strings.Contains(*opts.PresetIni, native.Key+" = "+output+"\n") {
			t.Fatal("documented native boolean encoding differs from actual INI", native, opts.PresetIni)
		}
	}
	d := EngineParameterDefinitions("strata")["kv_resident"]
	for _, n := range append(append([]int64{}, d.AllowedValues...), 0, 40000, 65537) {
		allowed := false
		for _, value := range d.AllowedValues {
			allowed = allowed || n == value
		}
		err := validateEngineParameters("strata", map[string]json.RawMessage{"kv_resident": json.RawMessage(strconv.FormatInt(n, 10))})
		if (err == nil) != allowed {
			t.Fatal("documented Strata choices differ from validator", n, err)
		}
	}
}
