package backends

import "testing"

func TestNativeExecutable(t *testing.T) {
	for _, path := range []string{`C:\Model Engines\b12359\llama-server.exe`, `/synthetic/engine A/llama-server`, `llama-server`} {
		for _, command := range []string{path, `"` + path + `"`, `'` + path + `'`} {
			got, err := NativeExecutable(command)
			if err != nil || got != path {
				t.Fatalf("%q: %q %v", command, got, err)
			}
		}
	}
	for _, command := range []string{"", `"unterminated`, `"exe" --api-key "secret"`, "exe\n--flag", "exe\x00"} {
		if _, err := NativeExecutable(command); err == nil {
			t.Fatalf("accepted %q", command)
		}
	}
}
