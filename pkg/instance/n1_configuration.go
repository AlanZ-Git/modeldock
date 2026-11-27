package instance

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// ConfigurationSnapshot contains no paths, keys, environment or live tokens.
// Only a server-saved snapshot is accepted by the restore endpoint.
type ConfigurationSnapshot struct {
	Engine           string                                `json:"engine,omitempty"`
	Target           string                                `json:"target_model"`
	Parameters       map[string]map[string]json.RawMessage `json:"configured_parameters"`
	Mappings         map[string]string                     `json:"mapping_digests"`
	Recipe           *RecipeRef                            `json:"active_recipe"`
	DeploymentDigest string                                `json:"deployment_digest"`
}

func mappingDigest(m ControlModel) string {
	b, _ := json.Marshal([]string{m.Path, m.Projector})
	if m.Strata != nil {
		b, _ = json.Marshal(struct {
			Path, Projector string
			Strata          any
		}{m.Path, m.Projector, m.Strata})
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (i *Instance) N1Configuration() ConfigurationSnapshot {
	opts := i.GetOptions()
	out := ConfigurationSnapshot{Target: opts.Control.Target, Parameters: map[string]map[string]json.RawMessage{}, Mappings: map[string]string{}, DeploymentDigest: opts.DeploymentDigest}
	if opts.ActiveRecipe != nil {
		ref := *opts.ActiveRecipe
		out.Recipe = &ref
	}
	for id, m := range opts.Control.Models {
		out.Mappings[id] = mappingDigest(m)
		b, _ := json.Marshal(m.Parameters)
		params := map[string]json.RawMessage{}
		if string(b) != "null" {
			_ = json.Unmarshal(b, &params)
		}
		out.Parameters[id] = params
	}
	out.Engine = opts.Control.Engine
	return out
}
func (i *Instance) RestoreN1Configuration(saved ConfigurationSnapshot) (*Options, error) {
	opts, err := i.GetOptions().Clone()
	if err != nil {
		return nil, err
	}
	if opts.Control == nil || len(opts.Control.Models) != len(saved.Mappings) {
		return nil, controlError("configuration_mapping_changed")
	}
	for id, m := range opts.Control.Models {
		if saved.Mappings[id] != mappingDigest(m) {
			return nil, controlError("configuration_mapping_changed")
		}
		m.Parameters = saved.Parameters[id]
		opts.Control.Models[id] = m
	}
	opts.Control.Engine = saved.Engine
	opts.Control.Target = saved.Target
	opts.ActiveRecipe = saved.Recipe
	opts.DeploymentDigest = saved.DeploymentDigest
	opts.PresetIni = nil
	if err = opts.ValidateControlled(i.appConfig()); err != nil {
		return nil, err
	}
	return opts, nil
}
