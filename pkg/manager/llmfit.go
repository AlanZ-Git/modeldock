package manager

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"llamactl/pkg/database"
	"llamactl/pkg/instance"
)

const LLMFitCommit = "26450cccaf3a3f14b1822875f2473847a744a718"
const LLMFitVersion = "1.1.20"

// Deliberately no model name, download, provider URL, path or argv in this API.
// System/user identifiers and generated command strings are not returned.
type llmfitModel struct {
	Name      string   `json:"name"`
	Runtime   string   `json:"runtime"`
	Fit       string   `json:"fit_level"`
	Quant     string   `json:"best_quant"`
	TPS       *float64 `json:"estimated_tps"`
	Required  *float64 `json:"memory_required_gb"`
	Available *float64 `json:"memory_available_gb"`
	Context   *int64   `json:"effective_context_length"`
}

func llmfitModels(data []byte) ([]llmfitModel, error) {
	var out struct {
		Models []llmfitModel `json:"models"`
	}
	if json.Unmarshal(data, &out) != nil || out.Models == nil || len(out.Models) > 5 {
		return nil, protocolError("llmfit_output_invalid")
	}
	for _, m := range out.Models {
		if len(m.Name) < 1 || len(m.Name) > 256 || strings.ContainsAny(m.Name, "\r\n\x00") || len(m.Runtime) > 32 || len(m.Quant) > 32 || len(m.Fit) > 32 {
			return nil, protocolError("llmfit_output_invalid")
		}
		if m.Context != nil && (*m.Context < 0 || *m.Context > 1<<31) {
			return nil, protocolError("llmfit_output_invalid")
		}
		for _, v := range []*float64{m.TPS, m.Required, m.Available} {
			if v != nil && (*v < 0 || *v > 1e12) {
				return nil, protocolError("llmfit_output_invalid")
			}
		}
	}
	return out.Models, nil
}
func (im *instanceManager) n1LLMFit(ctx context.Context, n *n1Coordinator, inst *instance.Instance, scope, method string, body []byte) (int, any, error) {
	cfg := im.globalConfig.N1.LLMFit
	reason := ""
	if instance.VerifyPinnedFile(cfg.Command, cfg.SHA256) != nil {
		reason = "llmfit_not_configured_or_pin_changed"
	}
	capability := map[string]any{"available": reason == "", "reason": reason, "version": LLMFitVersion, "source_commit": LLMFitCommit, "authority": "recommendation_only", "proof": "estimate_not_measured", "limits": map[string]int{"models": 5, "stdout_bytes": 65536, "seconds": 15}, "limitations": []string{"requires_stopped_controlled_instance", "hardware_detection_is_upstream_estimate", "no_strata_runtime_estimator", "no_download_run_or_apply_authority", "administrator_pin_not_remote_attestation"}}
	if method == "GET" {
		return 200, capability, nil
	}
	if method != "POST" {
		return 0, nil, protocolError("n1_not_found")
	}
	var req struct{ n1Envelope }
	if err := n1Decode(body, &req); err != nil {
		return 0, nil, err
	}
	if err := n1CheckEnvelope(inst, req.n1Envelope, false); err != nil {
		return 0, nil, err
	}
	payload := n1JSON(map[string]any{"action": "llmfit_recommend", "request": req})
	if old, err := n.store.Lookup(ctx, scope, inst.Name, req.Boot, req.Key); err == nil {
		if old.PayloadDigest != database.N1Digest(payload) {
			return 0, nil, protocolError("idempotency_conflict")
		}
		return im.n1View(ctx, n, old)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}
	if err := n1CheckEnvelope(inst, req.n1Envelope, true); err != nil {
		return 0, nil, err
	}
	if reason != "" {
		return 200, capability, nil
	}
	m, err := inst.BeginControl(req.Boot, *req.Revision, true, false)
	if err != nil {
		return 0, nil, err
	}
	defer m.Close()
	if inst.IsRunning() {
		return 0, nil, instance.BusyError()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, _, err := n.store.Accept(ctx, database.ExecutionRun{ID: newControlID(), Kind: "switch", Scope: scope, Instance: inst.Name, Boot: req.Boot, Key: req.Key, Payload: payload, Manifest: payload, Deadline: time.Now().Add(15 * time.Second).UnixMilli(), Budget: database.RunBudget{Requests: 1, Tokens: 1, Bytes: 65536}})
	if err != nil {
		return 0, nil, err
	}
	if _, _, err = n.store.Dispatch(ctx, r.ID, "llmfit", payload, 1, 65536); err != nil {
		return 0, nil, err
	}
	var data []byte
	cleanup := "released"
	// Exact version, exact finite argv. No output-llamacpp, no force-runtime,
	// no hardware overrides and no executable discovery or package installation.
	data, cleanup, err = m.RunFit(ctx, cfg.Command, []string{"--version"})
	if err == nil && strings.TrimSpace(string(data)) != "llmfit "+LLMFitVersion {
		err = protocolError("llmfit_version_unsupported")
	}
	if err == nil {
		if instance.VerifyPinnedFile(cfg.Command, cfg.SHA256) != nil {
			err = protocolError("llmfit_pin_changed")
		}
	}
	if err == nil {
		data, cleanup, err = m.RunFit(ctx, cfg.Command, []string{"recommend", "--json", "--limit", "5", "--runtime", "llamacpp", "--min-fit", "marginal"})
	}
	var models []llmfitModel
	if err == nil {
		models, err = llmfitModels(data)
	}
	state, code := "succeeded", ""
	if err != nil {
		state = "failed"
		code = deploymentError(ctx, err)
		models = nil
	}
	result := map[string]any{"state": state, "error_code": code, "models": models, "proof": "estimate_not_measured", "authority": "recommendation_only", "version": LLMFitVersion, "source_commit": LLMFitCommit, "cleanup_state": cleanup}
	if cleanup != "released" {
		m.FinishControl("interrupted", "")
	}
	if _, e := n.store.Append(context.Background(), r.ID, "llmfit_recommendation", "llmfit", n1JSON(result)); e != nil {
		return 0, nil, e
	}
	if e := n.store.Freeze(context.Background(), r.ID, state, cleanup, n1JSON(result)); e != nil {
		return 0, nil, e
	}
	r, err = n.store.Get(context.Background(), r.ID)
	return im.n1View(context.Background(), n, r)
}
