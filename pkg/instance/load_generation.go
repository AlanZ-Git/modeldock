package instance

import "encoding/json"

// Daily load-profile use accepts caller prompt/generation, not an evaluation's
// template, prefix, token limit or synthetic fixture. The bounded public request
// allowlist is unchanged; arbitrary backend fields are never forwarded.
func applyLoadGeneration(body []byte) ([]byte, error) {
	fields, err := ControlObject(body, "model", "messages", "stream", "max_tokens", "temperature", "top_p", "top_k", "min_p", "seed", "chat_template_kwargs")
	if err != nil {
		return nil, controlError("request_contract_mismatch")
	}
	var strict map[string]json.RawMessage
	if StrictJSON(body, &strict) != nil {
		return nil, controlError("request_contract_mismatch")
	}
	params := map[string]json.RawMessage{}
	for k, v := range fields {
		if k != "model" && k != "messages" && k != "stream" {
			params[k] = v
		}
	}
	// Supply a validation-only sentinel for the legacy required-field validator.
	// It is never inserted into fields or the forwarded body.
	if _, ok := params["max_tokens"]; !ok {
		params["max_tokens"] = json.RawMessage(`1`)
	}
	if ValidateRequestContract(RequestContract{TemplateVersion: "request-validation-only", Parameters: params}) != nil {
		return nil, controlError("request_contract_mismatch")
	}
	if raw, ok := fields["stream"]; ok && string(raw) != "true" && string(raw) != "false" {
		return nil, controlError("request_contract_mismatch")
	}
	var messages []map[string]json.RawMessage
	if json.Unmarshal(fields["messages"], &messages) != nil || len(messages) == 0 || len(messages) > 256 {
		return nil, controlError("request_contract_mismatch")
	}
	for _, m := range messages {
		var role, content string
		if len(m) != 2 || json.Unmarshal(m["role"], &role) != nil || json.Unmarshal(m["content"], &content) != nil || (role != "user" && role != "assistant" && role != "system") {
			return nil, controlError("request_contract_mismatch")
		}
	}
	return json.Marshal(fields)
}
