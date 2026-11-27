package instance

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type N1Generation struct {
	State            string            `json:"state"`
	Quality          string            `json:"quality"`
	ErrorCode        string            `json:"error_code,omitempty"`
	PromptTokens     *int64            `json:"prompt_tokens"`
	CompletionTokens *int64            `json:"completion_tokens"`
	DurationMS       *int64            `json:"duration_ms"`
	Truncated        bool              `json:"truncated"`
	Body             []byte            `json:"-"`
	PromptPerSecond  *float64          `json:"prompt_tokens_per_second"`
	DecodePerSecond  *float64          `json:"decode_tokens_per_second"`
	PromptMS         *float64          `json:"prompt_ms"`
	DecodeMS         *float64          `json:"decode_ms"`
	MetricReasons    map[string]string `json:"metric_reasons"`
}

func (m *Maintenance) GenerateN1(ctx context.Context, model string, messages json.RawMessage, contract RequestContract, maxBytes int64) (out N1Generation, err error) {
	started := time.Now()
	out.State = "failed"
	out.Quality = "unknown"
	out.MetricReasons = map[string]string{"prompt_tokens": "usage_unavailable", "completion_tokens": "usage_unavailable", "prompt_tokens_per_second": "timings_unavailable", "decode_tokens_per_second": "timings_unavailable", "prompt_ms": "timings_unavailable", "decode_ms": "timings_unavailable"}
	defer func() { ms := time.Since(started).Milliseconds(); out.DurationMS = &ms }()
	if err = m.CheckControl(ctx, true); err != nil {
		return out, err
	}
	if maxBytes < 1 || maxBytes > 1<<20 {
		return out, controlError("invalid_test_budget")
	}
	if err = ValidateRequestContract(contract); err != nil {
		return out, err
	}
	s := m.instance.ControlSnapshot()
	if s.State != "ready" || s.ActualModel != model {
		return out, controlError("model_not_ready")
	}
	raw, _ := json.Marshal(map[string]any{"model": model, "messages": messages, "stream": false})
	body, err := applyRequestContract(raw, contract)
	if err != nil {
		return out, err
	}
	endpoint := "http://" + net.JoinHostPort(m.instance.GetHost(), strconv.Itoa(m.instance.GetPort())) + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := m.instance.backendAPIKey(m.instance.GetOptions()); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	if err = m.CheckControl(ctx, true); err != nil {
		return out, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return out, controlError("generation_transport_failed")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return out, controlError("generation_transport_failed")
	}
	if int64(len(b)) > maxBytes {
		out.Truncated = true
		return out, controlError("output_truncated")
	}
	if resp.StatusCode != 200 {
		return out, controlError("generation_backend_failed")
	}
	var result struct {
		Model   string          `json:"model"`
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Timings *struct {
			PromptPerSecond *float64 `json:"prompt_per_second"`
			DecodePerSecond *float64 `json:"predicted_per_second"`
			PromptMS        *float64 `json:"prompt_ms"`
			DecodeMS        *float64 `json:"predicted_ms"`
		} `json:"timings"`
		Usage *struct {
			Prompt     *int64 `json:"prompt_tokens"`
			Completion *int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &result) != nil || len(result.Choices) != 1 || (len(result.Error) > 0 && string(result.Error) != "null") {
		return out, controlError("generation_response_invalid")
	}
	if result.Model != model {
		return out, controlError("generation_model_mismatch")
	}
	if result.Usage != nil {
		if result.Usage.Prompt != nil && *result.Usage.Prompt >= 0 {
			out.PromptTokens = result.Usage.Prompt
		}
		if result.Usage.Completion != nil && *result.Usage.Completion >= 0 {
			out.CompletionTokens = result.Usage.Completion
		}
	}
	if out.PromptTokens != nil {
		delete(out.MetricReasons, "prompt_tokens")
	}
	if out.CompletionTokens != nil {
		delete(out.MetricReasons, "completion_tokens")
	}
	if result.Timings != nil {
		for _, metric := range []struct {
			key    string
			source *float64
			target **float64
		}{
			{"prompt_tokens_per_second", result.Timings.PromptPerSecond, &out.PromptPerSecond},
			{"decode_tokens_per_second", result.Timings.DecodePerSecond, &out.DecodePerSecond},
			{"prompt_ms", result.Timings.PromptMS, &out.PromptMS},
			{"decode_ms", result.Timings.DecodeMS, &out.DecodeMS},
		} {
			if metric.source != nil && *metric.source > 0 && !math.IsNaN(*metric.source) && !math.IsInf(*metric.source, 0) {
				*metric.target = metric.source
				delete(out.MetricReasons, metric.key)
			} else {
				out.MetricReasons[metric.key] = "timing_missing_or_nonpositive"
			}
		}
	}
	var maxTokens int64
	_ = json.Unmarshal(contract.Parameters["max_tokens"], &maxTokens)
	out.Body = []byte(result.Choices[0].Message.Content)
	if result.Choices[0].FinishReason == "length" || (out.CompletionTokens != nil && *out.CompletionTokens > maxTokens) {
		out.Truncated = true
		return out, controlError("output_truncated")
	}
	// N1's text-only request contract does not authorize tool calls or filtering
	// as a successful completion. A missing/unknown finish is not proof of output.
	if result.Choices[0].FinishReason != "stop" {
		return out, controlError("generation_response_invalid")
	}
	if strings.TrimSpace(string(out.Body)) == "" {
		return out, controlError("generation_empty_response")
	}
	if err = m.CheckControl(ctx, true); err != nil {
		return out, err
	}
	out.State = "succeeded"
	out.Quality = "synthetic_only"
	return out, nil
}
