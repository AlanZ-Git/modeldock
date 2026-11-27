package manager

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"llamactl/pkg/database"
	"llamactl/pkg/instance"
)

// N1FitOptions requests an estimate, not a loadability or speed assertion.
// Context is the single candidate's explicit context; fit may not shrink it.
type N1FitOptions struct {
	MarginMiB *int `json:"gpu_free_margin_mib"`
}

type N1FitCapability struct {
	EngineParameters map[string]map[string]instance.ParameterCapability `json:"engine_parameters"`
	Available        bool                                               `json:"available"`
	Reason           string                                             `json:"reason"`
	SourceCommit     string                                             `json:"source_commit"`
	Build            string                                             `json:"build"`
	Engine           string                                             `json:"engine_identity"`
	Parameters       map[string]instance.ParameterCapability            `json:"parameters"`
	Limitations      []string                                           `json:"limitations"`
	Configuration    *instance.ConfigurationSnapshot                    `json:"configuration,omitempty"`
}

func (im *instanceManager) n1FitCapability() N1FitCapability {
	c := im.globalConfig.N1
	out := N1FitCapability{EngineParameters: map[string]map[string]instance.ParameterCapability{"strata": instance.EngineParameters("strata"), "llama_cpp": instance.EngineParameters("llama_cpp")}, SourceCommit: instance.LlamaSourceCommit, Build: instance.LlamaReleaseBuild, Engine: c.EngineIdentity, Parameters: instance.EngineParameters("llama_cpp"), Limitations: []string{"administrator_pinned_binary_not_remote_version_attestation", "estimate_only_not_actual_load", "kv_support_depends_on_model_and_device", "placement_CPU_or_CUDA_only", "explicit_context_not_reduced"}}
	switch {
	case runtime.GOOS != "linux" && runtime.GOOS != "windows":
		out.Reason = "owned_tree_unsupported"
	case c.FitCommand == "":
		out.Reason = "fit_not_configured"
	case !filepath.IsAbs(c.FitCommand):
		out.Reason = "fit_command_requires_absolute_path"
	default:
		want, err := hex.DecodeString(c.FitSHA256)
		if err != nil || len(want) != sha256.Size {
			out.Reason = "fit_binary_digest_required"
			return out
		}
		f, err := os.Open(c.FitCommand)
		if err != nil {
			out.Reason = "fit_binary_unavailable"
			return out
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 || (runtime.GOOS != "windows" && info.Mode()&0111 == 0) {
			out.Reason = "fit_binary_unavailable"
			return out
		}
		h := sha256.New()
		if _, err = io.Copy(h, io.LimitReader(f, (256<<20)+1)); err != nil || hex.EncodeToString(h.Sum(nil)) != hex.EncodeToString(want) {
			out.Reason = "fit_binary_changed"
			return out
		}
		out.Available = true
	}
	return out
}

func validateN1Fit(eval n1Evaluation) error {
	if eval.Fit == nil {
		return nil
	}
	if len(eval.Candidates) != 1 || eval.Budget.Requests != 1 || eval.Budget.Bytes < 65536 || eval.Fit.MarginMiB == nil || *eval.Fit.MarginMiB < 0 || *eval.Fit.MarginMiB > 1048576 {
		return protocolError("invalid_config")
	}
	var context int
	if json.Unmarshal(eval.Candidates[0].Deployment["context"], &context) != nil || context < 1 {
		return protocolError("fit_explicit_context_required")
	}
	return nil
}
func n1FitArgs(path string, c N1Candidate, f N1FitOptions) []string {
	args := []string{"-m", path, "-c", string(c.Deployment["context"]), "--fit-target", strconv.Itoa(*f.MarginMiB)}
	for _, pair := range [][2]string{{"batch", "-b"}, {"ubatch", "-ub"}, {"threads", "-t"}, {"kv_type_k", "-ctk"}, {"kv_type_v", "-ctv"}, {"flash_attention", "-fa"}} {
		raw, ok := c.Deployment[pair[0]]
		if !ok || string(raw) == "null" {
			continue
		}
		value := string(raw)
		if pair[0] == "kv_type_k" || pair[0] == "kv_type_v" {
			_ = json.Unmarshal(raw, &value)
		}
		if pair[0] == "flash_attention" {
			if value == "true" {
				value = "on"
			} else {
				value = "off"
			}
		}
		args = append(args, pair[1], value)
	}
	return args
}

func (im *instanceManager) n1FitWork(n *n1Coordinator, l *n1Live) {
	defer n.wg.Done()
	ctx, cancel := context.WithDeadline(l.reservation.Context(), time.UnixMilli(l.run.Deadline).Add(-time.Duration(l.eval.CleanupSeconds)*time.Second))
	defer cancel()
	n.mu.Lock()
	l.cancel = cancel
	n.mu.Unlock()
	m, err := l.reservation.BeginControl(true)
	cleanup := "released"
	var suggestion map[string]json.RawMessage
	c := l.eval.Candidates[0]
	if err == nil {
		cap := im.n1FitCapability()
		if !cap.Available {
			err = protocolError(cap.Reason)
		}
		if err == nil && l.inst.IsRunning() {
			err = instance.BusyError()
		}
		if err == nil {
			a, e := n.store.Artifact(ctx, c.ArtifactID)
			err = e
			if err == nil {
				var path, projector string
				path, projector, err = n.inventory.Resolve(ctx, a)
				if err == nil && projector != "" {
					err = protocolError("fit_projector_unsupported")
				}
				if err == nil {
					var output []byte
					err = im.n1Stage(ctx, n, l, "fit", func() error {
						opts, e := im.n1Candidate(ctx, n, l.inst, c, nil)
						if e != nil {
							return e
						}
						if e = im.n1EvaluationCapacity(l.inst, opts, l.eval.Capacity, true); e != nil {
							return e
						}
						var runErr error
						output, cleanup, runErr = m.RunFit(ctx, im.globalConfig.N1.FitCommand, n1FitArgs(path, c, *l.eval.Fit))
						return runErr
					})
					if err == nil {
						var fitted map[string]json.RawMessage
						fitted, err = instance.ParseFitOutput(output)
						if err != nil {
							err = protocolError("unsupported_fit_output")
						} else if string(fitted["context"]) != string(c.Deployment["context"]) {
							err = protocolError("fit_context_mismatch")
						} else {
							suggestion = map[string]json.RawMessage{}
							for k, v := range c.Deployment {
								suggestion[k] = v
							}
							delete(suggestion, "tensor_split")
							delete(suggestion, "tensor_overrides")
							for k, v := range fitted {
								suggestion[k] = v
							}
							// Combinations still go through the actual candidate authority.
							suggested := c
							suggested.Deployment = suggestion
							_, err = im.n1Candidate(ctx, n, l.inst, suggested, nil)
						}
					}
				}
			}
		}
		m.Close()
	}
	state := "succeeded"
	code := ""
	if err != nil {
		state = n1WorkState(ctx, err)
		code = deploymentError(ctx, err)
		suggestion = nil
	}
	result := n1JSON(map[string]any{"state": state, "error_code": code, "deployment": suggestion, "gpu_free_margin_mib": *l.eval.Fit.MarginMiB, "proof": "estimate_only", "cleanup_state": cleanup, "source_commit": instance.LlamaSourceCommit})
	if _, e := n.store.Append(context.Background(), l.run.ID, "fit_suggestion", "fit", result); e != nil {
		im.n1Block(n, l)
		return
	}
	n.mu.Lock()
	l.busy = false
	l.cancel = nil
	n.beginClosing(l, state)
	if cleanup != "released" {
		l.blocked = true
		l.busy = true
		n.mu.Unlock()
		return
	}
	l.busy = true
	n.wg.Add(1)
	n.mu.Unlock()
	im.n1Finish(n, l)
}

// Restore is an explicit config-only operation. It never loads, starts, resumes
// an owner or replays the source run. An ambiguous persistence requires inspection.
func (im *instanceManager) n1Restore(ctx context.Context, n *n1Coordinator, inst *instance.Instance, scope string, source database.ExecutionRun, body []byte) (int, any, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var req struct{ n1Envelope }
	if err := n1Decode(body, &req); err != nil {
		return 0, nil, err
	}
	if err := n1CheckEnvelope(inst, req.n1Envelope, false); err != nil {
		return 0, nil, err
	}
	payload := n1JSON(map[string]any{"action": "restore_configuration", "source_run_id": source.ID, "request": req})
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
	var manifest struct {
		Original *instance.ConfigurationSnapshot `json:"original_configuration"`
	}
	if source.Kind != "evaluation" || source.FrozenAt == nil || json.Unmarshal(source.Manifest, &manifest) != nil || manifest.Original == nil {
		return 0, nil, protocolError("configuration_snapshot_unavailable")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.active != nil || inst.IsRunning() {
		return 0, nil, instance.BusyError()
	}
	opts, err := inst.RestoreN1Configuration(*manifest.Original)
	if err != nil {
		return 0, nil, err
	}
	m, err := inst.BeginControl(req.Boot, *req.Revision, true, false)
	if err != nil {
		return 0, nil, err
	}
	defer m.Close()
	if err = m.VerifyRecovery(ctx); err != nil {
		return 0, nil, err
	}
	if *req.Revision == ^uint64(0) {
		return 0, nil, protocolError("revision_exhausted")
	}
	opts.ConfigRevision = *req.Revision + 1
	prepared, err := m.PrepareOptions(opts)
	if err != nil {
		return 0, nil, err
	}
	defer prepared.Close()
	r, _, err := n.store.Accept(ctx, database.ExecutionRun{ID: newControlID(), Kind: "switch", Scope: scope, Instance: inst.Name, Boot: req.Boot, Key: req.Key, Payload: payload, Manifest: payload, Deadline: time.Now().Add(30 * time.Second).UnixMilli(), Budget: database.RunBudget{Requests: 1, Tokens: 1, Bytes: 1}})
	if err != nil {
		return 0, nil, err
	}
	if _, _, err = n.store.Dispatch(ctx, r.ID, "restore", payload, 1, 1); err != nil {
		return 0, nil, err
	}
	err = prepared.PersistControl(ctx, func(next *instance.Instance) error { return im.persistInstance(next) })
	state := "succeeded"
	code := ""
	if err != nil {
		state = "failed"
		code = deploymentError(ctx, err)
		m.FinishControl("failed", "")
	} else {
		m.FinishControl("stopped", "")
	}
	if e := n.store.Freeze(context.Background(), r.ID, state, "released", n1JSON(map[string]any{"restored_from": source.ID, "revision": inst.ControlSnapshot().Revision, "configuration_only": true, "error_code": code})); e != nil {
		return 0, nil, e
	}
	r, err = n.store.Get(ctx, r.ID)
	return 200, r, err
}
