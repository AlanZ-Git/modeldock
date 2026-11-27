package backends

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLlamaV1RejectRemovedDefrag(t *testing.T) {
	for _, key := range []string{"defrag_thold", "dt", "defrag-thold"} {
		for _, value := range []string{"0", "0.1", "null"} {
			var opts LlamaServerOptions
			if err := json.Unmarshal([]byte(`{"`+key+`":`+value+`}`), &opts); err == nil {
				t.Errorf("removed %s=%s silently accepted", key, value)
			}
		}
	}
	opts := LlamaServerOptions{ExtraArgs: map[string]string{"defrag-thold": "0.1"}}
	if opts.Validate() == nil {
		t.Fatal("removed extra arg accepted")
	}
	if strings.Contains(strings.Join(opts.BuildCommandArgs(), " "), "defrag") {
		t.Fatal("removed flag emitted")
	}
	if _, err := opts.ParseCommand("llama-server -dt 0.1"); err == nil {
		t.Fatal("removed CLI accepted")
	}
}
