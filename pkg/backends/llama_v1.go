package backends

import (
	"fmt"
	"reflect"
	"strings"
)

// Upstream v1.0.0 replaces the old independent loading booleans with one mode.
// Keep unambiguous ordinary-instance settings readable, but never emit old flags.
func (o *LlamaServerOptions) v1LoadMode() (string, error) {
	legacy := o.Mlock || o.Mmap || o.NoMmap || o.DirectIO || o.NoDirectIO
	if o.LoadMode != "" && legacy {
		return "", fmt.Errorf("load_mode cannot be combined with legacy loading booleans")
	}
	if o.Mmap && o.NoMmap || o.DirectIO && o.NoDirectIO || o.DirectIO && (o.Mmap || o.Mlock || o.NoMmap) {
		return "", fmt.Errorf("conflicting legacy loading options; select load_mode explicitly")
	}
	if o.LoadMode != "" {
		switch o.LoadMode {
		case "auto", "none", "mmap", "mlock", "mmap+mlock", "dio":
			return o.LoadMode, nil
		}
		return "", fmt.Errorf("unsupported load_mode")
	}
	switch {
	case o.DirectIO:
		return "dio", nil
	case o.Mlock && o.NoMmap:
		return "mlock", nil
	case o.Mlock:
		return "mmap+mlock", nil
	case o.NoMmap:
		return "none", nil
	case o.Mmap:
		return "mmap", nil
	case o.NoDirectIO:
		return "auto", nil
	}
	return "", nil
}

var unsupportedV1Options = map[string]bool{
	"hf_repo_v": true, "hf_file_v": true, "ctx_size_draft": true, "spec_replace": true,
	"spec_ngram_check_rate": true, "model_vocoder": true, "tts_use_guide_tokens": true, "fim_qwen_1b": true,
}

func legacyLoadFlag(key string) bool {
	switch v1FlagKey(key) {
	case "mlock", "mmap", "no_mmap", "direct_io", "no_direct_io":
		return true
	}
	return false
}
func v1FlagKey(key string) string {
	key, _, _ = strings.Cut(strings.TrimLeft(key, "-"), "=")
	key = strings.ReplaceAll(key, "-", "_")
	if canonical, ok := llamaFieldMappings[key]; ok {
		key = canonical
	}
	return key
}
func (o *LlamaServerOptions) v1CommandOptions() *LlamaServerOptions {
	copy := *o
	copy.LoadMode, _ = o.v1LoadMode()
	copy.Mmap, copy.Mlock, copy.NoMmap, copy.DirectIO, copy.NoDirectIO = false, false, false, false, false
	v := reflect.ValueOf(&copy).Elem()
	typ := v.Type()
	for idx := 0; idx < v.NumField(); idx++ {
		key, _, _ := strings.Cut(typ.Field(idx).Tag.Get("json"), ",")
		if unsupportedV1Options[key] {
			v.Field(idx).SetZero()
		}
	}
	return &copy
}
