package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type bundle struct {
	Schema  int               `json:"schema"`
	Manager string            `json:"manager"`
	Engine  string            `json:"engine"`
	Files   map[string]string `json:"files"`
}
type installation struct {
	Root         string `json:"root"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	BackendFirst int    `json:"backend_first"`
	BackendLast  int    `json:"backend_last"`
	ManifestHash string `json:"manifest_sha256"`
	ConfigHash   string `json:"config_sha256"`
}

func fileHash(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func readJSON(path string, v any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func writeNew(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	return f.Sync()
}
func jsonBytes(v any) []byte { b, _ := json.MarshalIndent(v, "", "  "); return append(b, '\n') }
func verifyBundle(root string) (bundle, error) {
	var m bundle
	p, e := confinedPath(root, "manifest.json")
	if e != nil {
		return m, e
	}
	if e = readJSON(p, &m); e != nil {
		return m, e
	}
	if m.Schema != 1 || len(m.Files) == 0 || m.Files[m.Manager] == "" || m.Files[m.Engine] == "" {
		return m, fmt.Errorf("incomplete manifest")
	}
	for name, want := range m.Files {
		p, e := confinedPath(root, name)
		if e != nil {
			return m, e
		}
		got, e := fileHash(p)
		if e != nil {
			return m, e
		}
		if got != want {
			return m, fmt.Errorf("hash mismatch: %s", name)
		}
	}
	return m, nil
}
func configBytes(root, host string, m bundle, port, first, last int) []byte {
	state := filepath.Join(root, "state", "daily")
	return jsonBytes(map[string]any{
		"server":    map[string]any{"host": host, "port": port, "allowed_origins": []string{fmt.Sprintf("http://%s:%d", host, port)}, "allowed_headers": []string{"Authorization", "Content-Type", "X-API-Key", "X-Ready-Token", "X-Service-Use", "X-Prompt-Template-Version", "X-Prompt-Digest", "X-Request-Timeout-Seconds"}},
		"data_dir":  state,
		"database":  map[string]any{"path": filepath.Join(state, "llamactl.db")},
		"instances": map[string]any{"instances_dir": filepath.Join(state, "instances"), "logs_dir": filepath.Join(root, "logs", "daily"), "port_range": []int{first, last}, "default_auto_restart": false, "default_on_demand_start": false, "default_idle_timeout": 0},
		"backends":  map[string]any{"llama-cpp": map[string]any{"command": filepath.Join(root, m.Engine), "cache_dir": filepath.Join(state, "cache"), "args": []string{}, "docker": map[string]any{"enabled": false}}},
		"auth":      map[string]any{"require_management_auth": true, "require_inference_auth": true},
	})
}
func initialize(root string, port, first, last int, protect func([]byte) ([]byte, error)) error {
	return initializeHost(root, "127.0.0.1", port, first, last, protect)
}
func initializeHost(root, host string, port, first, last int, protect func([]byte) ([]byte, error)) error {
	if e := validateHost(host); e != nil {
		return e
	}
	if port < 1024 || port > 65535 || first < 1024 || first >= last || last > 65535 || (port >= first && port <= last) {
		return fmt.Errorf("invalid or overlapping ports")
	}
	// Never adopt an existing database, configuration, secret, or partially initialized root.
	for _, rel := range []string{"daily", "state", "logs", "backups", "installation.json"} {
		p, e := confinedPath(root, rel)
		if e != nil {
			return e
		}
		if _, e = os.Lstat(p); !os.IsNotExist(e) {
			return fmt.Errorf("existing %s refused; initialize a new empty installation", rel)
		}
	}
	m, e := verifyBundle(root)
	if e != nil {
		return e
	}
	key := make([]byte, 32)
	if _, e = rand.Read(key); e != nil {
		return e
	}
	protected, e := protect([]byte(hex.EncodeToString(key)))
	if e != nil {
		return e
	}
	config := configBytes(root, host, m, port, first, last)
	mh, e := fileHash(filepath.Join(root, "manifest.json"))
	if e != nil {
		return e
	}
	for _, rel := range []string{"daily", "state/daily", "state/daily/home", "state/daily/cache", "logs/daily", "backups"} {
		if e = os.MkdirAll(filepath.Join(root, rel), 0700); e != nil {
			return e
		}
	}
	if e = writeNew(filepath.Join(root, "daily", "admin.dpapi"), protected); e != nil {
		return e
	}
	if e = writeNew(filepath.Join(root, "daily", "config.json"), config); e != nil {
		return e
	}
	if e = writeNew(filepath.Join(root, "state", "daily", "resource-policy.json"), []byte("{\"version\":1,\"allow_ai\":false,\"revision\":1}\n")); e != nil {
		return e
	}
	ch := sha256.Sum256(config)
	return writeNew(filepath.Join(root, "installation.json"), jsonBytes(installation{root, host, port, first, last, mh, hex.EncodeToString(ch[:])}))
}
func loadInstallation(root string) (installation, bundle, error) {
	var i installation
	var m bundle
	for _, p := range []string{"installation.json", "daily/config.json", "daily/admin.dpapi", "state/daily", "logs/daily"} {
		if _, e := confinedPath(root, p); e != nil {
			return i, m, e
		}
	}
	if e := readJSON(filepath.Join(root, "installation.json"), &i); e != nil {
		return i, m, e
	}
	if i.Root != root {
		return i, m, fmt.Errorf("initialized installation was moved; use a fresh root, do not reuse absolute state")
	}
	mh, e := fileHash(filepath.Join(root, "manifest.json"))
	if e != nil || mh != i.ManifestHash {
		return i, m, fmt.Errorf("manifest changed")
	}
	ch, e := fileHash(filepath.Join(root, "daily", "config.json"))
	if e != nil || ch != i.ConfigHash {
		return i, m, fmt.Errorf("configuration changed; manual upgrade is not supported")
	}
	m, e = verifyBundle(root)
	return i, m, e
}
