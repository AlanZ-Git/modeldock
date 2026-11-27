package instance

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFitOutputAutoLayers(t *testing.T) {
	patch, err := ParseFitOutput([]byte("-c 4096 -ngl -1\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(patch["context"]) != "4096" || string(patch["gpu_layers"]) != "999" {
		t.Fatal("auto layers must become explicit all-layer deployment without changing context", patch)
	}
	b, _ := json.Marshal(patch)
	normalized, err := NormalizeControlPatch(b)
	if err != nil || string(normalized["gpu_layers"]) != "999" || string(normalized["context"]) != "4096" {
		t.Fatal("suggestion must pass normal candidate normalization", normalized, err)
	}
	if _, err := NormalizeControlPatch([]byte(`{"context":4096,"gpu_layers":-1}`)); err == nil {
		t.Fatal("remote negative GPU layers must remain forbidden")
	}
}

func TestFitOutputPinnedGrammar(t *testing.T) {
	for _, line := range []string{`-c 4096 -ngl 99`, `-c 8192 -ngl 20 -ts 2,1 -ot "blk\.0\.ffn_(gate|up|gate_up|down).*=CPU,blk\.1\.ffn_down.*=CUDA0"`, `-c 4096 -ngl 0 -ot "blk\.999\.ffn_(up|down|gate_up|gate)_(ch|)exps=CPU"`} {
		patch, err := ParseFitOutput([]byte(line + "\n"))
		if err != nil {
			t.Fatal(line, err)
		}
		b, _ := json.Marshal(patch)
		if _, err = NormalizeControlPatch(b); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []string{`-c 0 -ngl 99`, `-c 4096 -ngl -2`, `-c 4096 -ngl -20`, `-c 4096 -ngl -999`, `-c 4096 -ngl -01`, `-c 4096 -ngl +1`, `-c 4096 -ngl -1; unsafe`, `-c 4096 -ngl 9999`, `-c 4096 -ngl 2; touch x`, `-c 4096 -ngl 2 -ot "general.*=CPU"`, `-c 4096 -ngl 2 -ot "blk\.0\.ffn_down.*=RPC0"`, `-c 4096 -ngl 2 -ts 0,0`, `-c 4096 -ngl 2 -ts 1.2,2`, `-c 4096 -ngl 2 -ts 01,2`, "-c 4096 -ngl 2\n-c 2 -ngl 2", strings.Repeat("x", 65537)} {
		if _, err := ParseFitOutput([]byte(line)); err == nil {
			t.Fatalf("accepted unsafe/unsupported output %q", line)
		}
	}
	for _, line := range []string{".*=CPU", `blk\.0\.ffn_down.*=CPU` + "\nmodel=x", `blk\.0\.ffn_down.*=CPU,blk\.0\.ffn_down.*=CPU`} {
		if ValidateFitPlacement("tensor_overrides", line) {
			t.Fatal("accepted", line)
		}
	}
}
func TestTargetPropsAndContextProof(t *testing.T) {
	for _, body := range []string{`{}`, `{"model_alias":"wrong","total_slots":1,"default_generation_settings":{"n_ctx":4096}}`, `{"model_alias":"m","total_slots":2,"default_generation_settings":{"n_ctx":4096}}`, `{"model_alias":"m","total_slots":1,"default_generation_settings":{"n_ctx":0}}`} {
		if _, err := parseTargetProps([]byte(body), "m"); err == nil {
			t.Fatal("weak target proof", body)
		}
	}
	if _, err := parseTargetProps([]byte(`{"model_alias":"m","total_slots":1,"default_generation_settings":{"n_ctx":4096}}`), "m"); err != nil {
		t.Fatal(err)
	}
	requested, actual, prompt, completion := int64(4096), int64(4096), int64(4000), int64(96)
	p := N1ContextProof{Requested: &requested, Actual: &actual, LoadVerified: true}
	p.ObserveGeneration(N1Generation{State: "succeeded", PromptTokens: &prompt, CompletionTokens: &completion})
	if !p.TargetLengthVerified {
		t.Fatal(p)
	}
	completion = 20
	p.ObserveGeneration(N1Generation{State: "succeeded", PromptTokens: &prompt, CompletionTokens: &completion})
	// A proof is per request, never a sticky claim from an earlier request.
	if p.TargetLengthVerified {
		t.Fatal("stale length proof", p)
	}
}
