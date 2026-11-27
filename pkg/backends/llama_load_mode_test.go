package backends

import (
	"strings"
	"testing"
)

func TestLlamaV1LoadModeTranslation(t *testing.T) {
	for _, tc := range []struct {
		opts LlamaServerOptions
		mode string
	}{
		{LlamaServerOptions{Mmap: true}, "mmap"}, {LlamaServerOptions{NoMmap: true}, "none"},
		{LlamaServerOptions{Mlock: true}, "mmap+mlock"}, {LlamaServerOptions{Mlock: true, NoMmap: true}, "mlock"},
		{LlamaServerOptions{DirectIO: true}, "dio"}, {LlamaServerOptions{NoDirectIO: true}, "auto"},
		{LlamaServerOptions{LoadMode: "dio"}, "dio"},
	} {
		if err := tc.opts.Validate(); err != nil {
			t.Fatal(err)
		}
		args := strings.Join(tc.opts.BuildCommandArgs(), " ")
		if args != "--load-mode "+tc.mode {
			t.Fatal(args)
		}
	}
	for _, opts := range []LlamaServerOptions{{Mmap: true, NoMmap: true}, {DirectIO: true, Mlock: true}, {LoadMode: "none", Mmap: true}, {LoadMode: "invalid"}, {ExtraArgs: map[string]string{"mmap": ""}}} {
		if opts.Validate() == nil {
			t.Fatal("ambiguous loading settings accepted", opts)
		}
	}
	opts := LlamaServerOptions{FIMQwen1_5BDefault: true}
	if got := strings.Join(opts.BuildCommandArgs(), " "); got != "--fim-qwen-1.5b-default" {
		t.Fatal(got)
	}
	for _, key := range []string{"hf_repo_v", "hfv", "hfrv", "hf_file_v", "hffv", "ctx_size_draft", "cd", "spec_replace", "spec_ngram_check_rate", "model_vocoder", "mv", "tts_use_guide_tokens", "fim_qwen_1b"} {
		opts := LlamaServerOptions{ExtraArgs: map[string]string{key: "1"}}
		if opts.Validate() == nil {
			t.Error("unsupported option", key)
		}
	}
}
