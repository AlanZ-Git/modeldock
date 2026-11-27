package instance

import (
	"context"
	"encoding/json"
)

type N1ContextProof struct {
	Requested            *int64 `json:"requested_context"`
	Actual               *int64 `json:"actual_context"`
	LoadVerified         bool   `json:"load_verified"`
	InferenceVerified    bool   `json:"inference_verified"`
	TargetLengthVerified bool   `json:"target_length_verified"`
	Reason               string `json:"reason"`
}

type targetProps struct {
	Alias    string `json:"model_alias"`
	Slots    int    `json:"total_slots"`
	Settings struct {
		Context *int64 `json:"n_ctx"`
	} `json:"default_generation_settings"`
}

func parseTargetProps(b []byte, model string) (*int64, error) {
	var props targetProps
	if json.Unmarshal(b, &props) != nil || props.Alias != model || props.Slots != 1 || props.Settings.Context == nil || *props.Settings.Context < 1 {
		return nil, controlError("target_probe_failed")
	}
	return props.Settings.Context, nil
}

func (m *Maintenance) N1Context(ctx context.Context, model string, parameters map[string]json.RawMessage) (N1ContextProof, error) {
	out := N1ContextProof{Reason: "target_length_not_tested"}
	if raw := parameters["context"]; len(raw) != 0 && string(raw) != "null" {
		var n int64
		if json.Unmarshal(raw, &n) == nil && n > 0 {
			out.Requested = &n
		}
	}
	if m.instance.IsStrata() {
		s, err := m.strataStatus(ctx, model, true)
		if err != nil {
			out.Reason = "target_identity_or_context_unverified"
			return out, err
		}
		out.Actual = s.Context
		if out.Actual == nil || *out.Actual < 1 || out.Requested != nil && *out.Actual != *out.Requested {
			out.Reason = "actual_context_mismatch"
			return out, controlError("actual_context_mismatch")
		}
		out.LoadVerified = true
		return out, nil
	}
	b, err := m.RouterRequest(ctx, "GET", "/props", model)
	if err != nil {
		out.Reason = "target_props_unavailable"
		return out, err
	}
	out.Actual, err = parseTargetProps(b, model)
	if err != nil {
		out.Reason = "target_identity_or_context_unverified"
		return out, err
	}
	if out.Requested != nil && *out.Actual < *out.Requested {
		out.Reason = "actual_context_below_requested"
		return out, controlError("actual_context_mismatch")
	}
	out.LoadVerified = true
	return out, nil
}

func (p *N1ContextProof) ObserveGeneration(g N1Generation) {
	p.TargetLengthVerified = false
	p.InferenceVerified = g.State == "succeeded"
	if !p.LoadVerified || !p.InferenceVerified {
		p.Reason = "load_or_inference_failed"
		return
	}
	if p.Requested == nil {
		p.Reason = "explicit_target_not_declared"
		return
	}
	if g.PromptTokens == nil || g.CompletionTokens == nil {
		p.Reason = "usage_unavailable"
		return
	}
	// One fresh load, one non-streaming request, context shifting disabled. This is
	// token-count evidence, not a quality test or a proof for untested lengths.
	total := *g.PromptTokens + *g.CompletionTokens
	if total >= *p.Requested && p.Actual != nil && total <= *p.Actual {
		p.TargetLengthVerified = true
		p.Reason = ""
	} else {
		p.Reason = "request_did_not_reach_target_length"
	}
}
