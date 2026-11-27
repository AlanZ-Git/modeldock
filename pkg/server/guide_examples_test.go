package server

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Execute the served client examples against the actual product HTTP handlers,
// not copied JSON fixtures or a mocked frontend. Everything is task-local synthetic.
func TestLoadProfileGuideExamplesHTTP(t *testing.T) {
	f, _ := loadFixture(t)
	a := n1RegisterIdentityHTTP(t, f, n1SyntheticGGUF())
	lpInstallStrata(t, f, a)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "synthetic-example-key")
	if err = os.WriteFile(keyFile, []byte("synthetic-management-key"), 0600); err != nil {
		t.Fatal(err)
	}
	scopedKey, _ := n1Key(t, f, "served-example-caller", []string{"discover", "service_use", "inference"})
	scopedFile := filepath.Join(t.TempDir(), "synthetic-scoped-example-key")
	if err = os.WriteFile(scopedFile, []byte(scopedKey), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(topic, name, preamble, credentialFile string) {
		t.Helper()
		r, err := f.front.Client().Get(f.front.URL + "/api/guide/" + topic + ".md")
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil || r.StatusCode != 200 {
			t.Fatal("example HTTP", err)
		}
		match := regexp.MustCompile("(?s)```python\\n(.*?)\\n```").FindSubmatch(b)
		if len(match) != 2 {
			t.Fatal("missing complete Python example", topic)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, python, "-")
		cmd.Stdin = strings.NewReader(preamble + string(match[1]))
		cmd.Env = append(os.Environ(), "BASE="+f.front.URL, "API_KEY_FILE="+credentialFile, "PROFILE_NAME="+name, "PROFILE_ID=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("served %s example: %v\n%s", topic, err, out)
		}
	}
	for _, engine := range []string{"llama_cpp", "strata"} {
		name := "SYNTHETIC served example " + engine
		p := lpSave(t, f, a, name, engine)
		run("query-version-restore", name, "", keyFile)
		name += " renamed"
		got := lpGlobalCall(t, f, "synthetic-management-key", "GET", "/api/v1/load-profiles/"+p["profile_id"].(string), nil, 200)
		if got["name"] != name || got["version"] != float64(4) {
			t.Fatal("served rename/update/restore example shape", got)
		}
		run("use-inference-release", name, "", scopedFile)
		// Replace only local interactive input with an explicit synthetic fixture PIN;
		// do not put it in a URL, environment, command argument or product response.
		run("delete-local-files", name, "import getpass\ngetpass.getpass = lambda _: '0042'\n", keyFile)
		lpGlobalCall(t, f, "synthetic-management-key", "GET", "/api/v1/load-profiles/"+p["profile_id"].(string), nil, 404)
	}
}
