package instance

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Fixed upstream source, not the release API's target_commitish or tag object.
const LlamaSourceCommit = "b1b770d90d94cad9e9ea5b993bdbc383a522fb28"
const LlamaReleaseBuild = "b12359"

var fitLine = regexp.MustCompile(`^-c ([0-9]+) -ngl (-1|[0-9]+)(?: -ts ([0-9,]+))?(?: -ot "([^"\r\n]+)")?$`)
var fitLayer = regexp.MustCompile(`^(0|[1-9][0-9]{0,2})$`)
var fitBuffer = regexp.MustCompile(`^(CPU|CUDA([0-9]|1[0-5]))$`)

// ValidateFitPlacement accepts only the four pattern templates emitted by the
// pinned common/fit.cpp, not a remotely programmable regex language.
func ValidateFitPlacement(key, value string) bool {
	if key == "tensor_split" {
		parts := strings.Split(value, ",")
		if len(parts) < 2 || len(parts) > 16 {
			return false
		}
		sum := uint64(0)
		for _, s := range parts {
			n, err := strconv.ParseUint(s, 10, 32)
			if err != nil || n > 1048576 || s != strconv.FormatUint(n, 10) {
				return false
			}
			sum += n
		}
		return sum > 0
	}
	if key != "tensor_overrides" || len(value) > 32768 {
		return false
	}
	parts := strings.Split(value, ",")
	if len(parts) == 0 || len(parts) > 1000 {
		return false
	}
	seen := map[string]bool{}
	for _, part := range parts {
		pattern, buffer, ok := strings.Cut(part, "=")
		if !ok || !fitBuffer.MatchString(buffer) || seen[pattern] || !strings.HasPrefix(pattern, `blk\.`) {
			return false
		}
		seen[pattern] = true
		layer, suffix, ok := strings.Cut(strings.TrimPrefix(pattern, `blk\.`), `\.`)
		if !ok || !fitLayer.MatchString(layer) {
			return false
		}
		switch suffix {
		case `ffn_(gate|up|gate_up|down).*`, `ffn_(gate|gate_up|down).*`, `ffn_down.*`, `ffn_(up|down|gate_up|gate)_(ch|)exps`:
		default:
			return false
		}
	}
	return true
}

// ParseFitOutput never shell-splits or executes output. New/unrecognized upstream
// syntax is explicitly unsupported rather than partially applied.
func ParseFitOutput(output []byte) (map[string]json.RawMessage, error) {
	if len(output) > 65536 {
		return nil, fmt.Errorf("unsupported_fit_output")
	}
	fields := fitLine.FindStringSubmatch(strings.TrimSpace(string(output)))
	if fields == nil {
		return nil, fmt.Errorf("unsupported_fit_output")
	}
	c, err := strconv.Atoi(fields[1])
	if err != nil || c < 1 || c > 1048576 {
		return nil, fmt.Errorf("unsupported_fit_output")
	}
	ngl, err := strconv.Atoi(fields[2])
	if err != nil || ngl < -1 || ngl > 999 {
		return nil, fmt.Errorf("unsupported_fit_output")
	}
	if ngl == -1 {
		// Pinned fit can leave the default "auto" sentinel unchanged. With fit
		// disabled, llama_model::n_gpu_layers() resolves it to all layers plus
		// output. LLAMA_MAX_LAYERS is 512, so explicit 999 is equivalent and
		// stays within the existing nonnegative deployment schema.
		ngl = 999
	}
	out := map[string]json.RawMessage{"context": json.RawMessage(strconv.Itoa(c)), "gpu_layers": json.RawMessage(strconv.Itoa(ngl))}
	for idx, key := range []string{"tensor_split", "tensor_overrides"} {
		value := fields[idx+3]
		if value != "" {
			if !ValidateFitPlacement(key, value) {
				return nil, fmt.Errorf("unsupported_fit_output")
			}
			out[key], _ = json.Marshal(value)
		}
	}
	return out, nil
}
