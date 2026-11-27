package manager

import (
	"encoding/json"
	"llamactl/pkg/database"
	"llamactl/pkg/instance"
	"reflect"
	"testing"
)

func TestN1FitBudgetAndArgv(t *testing.T) {
	margin := 128
	c := N1Candidate{Deployment: map[string]json.RawMessage{"context": json.RawMessage(`4096`), "gpu_layers": json.RawMessage(`99`), "kv_type_k": json.RawMessage(`"f8_e4m3"`), "flash_attention": json.RawMessage(`false`)}}
	eval := n1Evaluation{Candidates: []N1Candidate{c}, Fit: &N1FitOptions{MarginMiB: &margin}, Budget: database.RunBudget{Requests: 1, Bytes: 65536}}
	if err := validateN1Fit(eval); err != nil {
		t.Fatal(err)
	}
	args := n1FitArgs("trusted model with spaces.gguf", c, *eval.Fit)
	want := []string{"-m", "trusted model with spaces.gguf", "-c", "4096", "--fit-target", "128", "-ctk", "f8_e4m3", "-fa", "off"}
	if !reflect.DeepEqual(args, want) {
		t.Fatal(args)
	}
	for _, context := range []string{`0`, `null`, `"4096"`} {
		eval.Candidates[0].Deployment["context"] = json.RawMessage(context)
		if validateN1Fit(eval) == nil {
			t.Fatal("invalid fit context", context)
		}
	}
	c.Deployment["context"] = json.RawMessage(`4096`)
	eval.Fit.MarginMiB = nil
	if validateN1Fit(eval) == nil {
		t.Fatal("missing explicit margin")
	}
	for _, kind := range []string{"f32", "f16", "bf16", "f8_e4m3", "q8_0", "q4_0", "q4_1", "iq4_nl", "q5_0", "q5_1"} {
		b, _ := json.Marshal(map[string]any{"kv_type_k": kind, "kv_type_v": kind, "flash_attention": true})
		if _, err := instance.NormalizeControlPatch(b); err != nil {
			t.Fatal(kind, err)
		}
	}
}
