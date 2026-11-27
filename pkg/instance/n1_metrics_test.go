package instance

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestN1GenerationTimingsAreMeasuredOrNull(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		measured    bool
	}{
		{"absent", "", false},
		{"nonpositive", `,"timings":{"prompt_per_second":0,"predicted_per_second":-1,"prompt_ms":0,"predicted_ms":-1},"usage":{"prompt_tokens":-1}`, false},
		{"measured", `,"timings":{"prompt_per_second":100,"predicted_per_second":20,"prompt_ms":100,"predicted_ms":50},"usage":{"prompt_tokens":10,"completion_tokens":1}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst, _ := protocolFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"model":"alpha","choices":[{"message":{"content":"synthetic"},"finish_reason":"stop"}]` + tc.extra + `}`))
			}))
			publishSyntheticReady(t, inst, "alpha")
			s := inst.ControlSnapshot()
			m, err := inst.BeginControl(s.BootID, s.Revision, true, false)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			g, err := m.GenerateN1(context.Background(), "alpha", json.RawMessage(`[{"role":"user","content":"synthetic"}]`), RequestContract{TemplateVersion: "v1", Parameters: map[string]json.RawMessage{"max_tokens": json.RawMessage(`8`)}}, 2048)
			if err != nil {
				t.Fatal(err)
			}
			if g.DurationMS == nil || *g.DurationMS < 0 {
				t.Fatal("missing generation duration", g)
			}
			for key, value := range map[string]*float64{"prompt_tokens_per_second": g.PromptPerSecond, "decode_tokens_per_second": g.DecodePerSecond, "prompt_ms": g.PromptMS, "decode_ms": g.DecodeMS} {
				if tc.measured {
					if value == nil || *value <= 0 || g.MetricReasons[key] != "" {
						t.Fatal(key, g)
					}
				} else if value != nil || g.MetricReasons[key] == "" {
					t.Fatal("unknown timing claimed", key, g)
				}
			}
			if !tc.measured && (g.PromptTokens != nil || g.MetricReasons["prompt_tokens"] == "") {
				t.Fatal("unknown usage claimed", g)
			}
		})
	}
}
