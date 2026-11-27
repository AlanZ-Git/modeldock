package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"llamactl/docs"

	"github.com/go-chi/chi/v5"
)

func (d controlAPIDoc) request(t *testing.T, method, path string, body []byte) {
	t.Helper()
	op := object(object(object(d["paths"])[path])[strings.ToLower(method)])
	schema := object(object(object(object(op["requestBody"])["content"])["application/json"])["schema"])
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatal(err)
	}
	if err := d.validate(schema, value); err != nil {
		t.Fatalf("request schema %s %s: %v", method, path, err)
	}
}

func getCurrentSpec(t *testing.T, f *deploymentFixture) controlAPIDoc {
	t.Helper()
	r, err := f.front.Client().Get(f.front.URL + "/api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	var d controlAPIDoc
	if err != nil || r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(b, &d) != nil {
		t.Fatalf("current spec HTTP: %s %v", b, err)
	}
	return d
}

func TestCurrentOpenAPIFullSourcesHTTP(t *testing.T) {
	f := newN1Fixture(t)
	d := getCurrentSpec(t, f)
	if d["openapi"] != "3.0.3" || object(d["info"])["version"] != "r4/2" || d["swagger"] != nil || d["basePath"] != nil {
		t.Fatal("dishonest version or duplicate base prefix")
	}
	if object(d["x-source-versions"])["legacy-swagger"] != "1.0" {
		t.Fatal("lost original version")
	}
	var legacy map[string]any
	b, _ := docs.Files.ReadFile("swagger.json")
	if json.Unmarshal(b, &legacy) != nil {
		t.Fatal("legacy")
	}
	// Every actual legacy operation survives conversion; control wins on overlap.
	for p, v := range object(legacy["paths"]) {
		if p == "/api/v1/instances/{name}/proxy" {
			p += "/{path}"
		}
		if p == "/v1/" {
			p += "{path}"
		}
		for method := range object(v) {
			if object(object(d["paths"])[p])[method] == nil {
				t.Fatalf("lost legacy %s %s", method, p)
			}
		}
	}
	source := readControlAPI(t)
	for p, v := range object(source["paths"]) {
		for method := range object(v) {
			if object(object(d["paths"])[p])[method] == nil {
				t.Fatalf("lost current %s %s", method, p)
			}
		}
	}
	for _, p := range []string{"/api/v1/resources", "/api/v1/resource-policy", "/api/v1/resource-policy/release", "/api/v1/load-profiles", "/api/v1/load-profiles/{id}", "/api/v1/load-profiles/use", "/api/v1/instances/{name}/load-profiles/{id}", "/llama-cpp/{name}/v1/{path}"} {
		if object(d["paths"])[p] == nil {
			t.Fatal("missing actual product route", p)
		}
	}
	// Resolve every local reference, including legacy definitions nested in arrays.
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				if !strings.HasPrefix(ref, "#/") {
					t.Fatalf("unexpected external ref %s", ref)
				}
				var target any = map[string]any(d)
				for _, key := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
					key = strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~")
					target = object(target)[key]
				}
				if target == nil {
					t.Fatalf("unresolved ref %s", ref)
				}
			}
			for _, v := range x {
				walk(v)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(map[string]any(d))
	methods := map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true, "trace": true}
	for p, v := range object(d["paths"]) {
		item := object(v)
		for method, op := range item {
			if !methods[method] {
				continue
			}
			o := object(op)
			if object(o["responses"]) == nil {
				t.Fatal("missing responses", p, method)
			}
			for _, forbidden := range []string{"consumes", "produces"} {
				if o[forbidden] != nil {
					t.Fatal("unconverted Swagger operation", p, forbidden)
				}
			}
			parameters := append(append([]any{}, apiArray(item["parameters"])...), apiArray(o["parameters"])...)
			declared := map[string]bool{}
			for _, v := range parameters {
				param := d.resolve(object(v))
				if param["in"] == "body" || param["type"] != nil || param["schema"] == nil {
					t.Fatal("unconverted parameter", p, param)
				}
				if param["in"] == "path" {
					declared[fmt.Sprint(param["name"])] = true
					if param["required"] != true {
						t.Fatal("optional path parameter", p, param)
					}
				}
			}
			for _, m := range regexp.MustCompile(`\{([^}]+)\}`).FindAllStringSubmatch(p, -1) {
				if !declared[m[1]] {
					t.Fatal("undeclared path selector", p, method, m[1])
				}
			}
			for _, r := range object(o["responses"]) {
				if object(r)["schema"] != nil {
					t.Fatal("unconverted response", p)
				}
			}
		}
	}
	// Every concrete product API route must be present, independent of either
	// documentation source. N1 wildcard dispatchers have finite topical operations;
	// frontend/Swagger assets are not product API operations.
	err := chi.Walk(f.front.Config.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !methods[strings.ToLower(method)] || !(strings.HasPrefix(route, "/api") || strings.HasPrefix(route, "/v1") || strings.HasPrefix(route, "/llama-cpp")) {
			return nil
		}
		if route == "/v1/*" || route == "/llama-cpp/{name}/v1/*" || route == "/api/v1/instances/{name}/proxy/*" {
			route = strings.TrimSuffix(route, "*") + "{path}"
		} else if strings.Contains(route, "*") {
			return nil
		}
		if method == "POST" && (route == "/api/v1/instances/{name}/inventory" || route == "/api/v1/instances/{name}/fit" || route == "/api/v1/instances/{name}/observation") {
			return nil // generic N1 dispatcher registers these but returns not_found
		}
		if route == "/api/guide/{topic}" {
			route += ".md"
		}
		if route != "/llama-cpp/{name}/" {
			route = strings.TrimSuffix(route, "/")
		}
		if object(object(d["paths"])[route])[strings.ToLower(method)] == nil {
			t.Errorf("actual router operation missing from current spec: %s %s", method, route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Validate actual HTTP index and topic-directory response shapes against full spec.
	for _, p := range []string{"/api", "/api/guide"} {
		r, err := http.Get(f.front.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil || r.StatusCode != 200 {
			t.Fatal(p, err)
		}
		d.response(t, "GET", p, 200, b)
	}
	// Converted legacy response schemas validate actual management HTTP bodies.
	code, body := f.call(t, "synthetic-management-key", "GET", "/api/v1/auth/keys", nil)
	if code != 200 {
		t.Fatalf("legacy actual HTTP: %d %s", code, body)
	}
	d.response(t, "GET", "/api/v1/auth/keys", 200, body)
}

func TestCurrentOpenAPIOwnerSnapshotsHTTP(t *testing.T) {
	f := newN1Fixture(t)
	d := getCurrentSpec(t, f)
	call := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		code, raw := f.call(t, "synthetic-management-key", method, path, body)
		if code != want {
			t.Fatalf("%s %s: %d %s", method, path, code, raw)
		}
		if body != nil {
			d.request(t, method, path, mustJSON(t, body))
		}
		d.response(t, method, path, code, raw)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	call("GET", "/api/v1/resources", nil, 200)
	p := "/api/v1/resource-policy"
	snapshot := call("GET", p, nil, 200)
	request := map[string]any{"allow_ai": false, "boot_id": snapshot["boot_id"], "expected_revision": snapshot["revision"]}
	request["boot_id"] = "not-this-policy-boot"
	call("PUT", p, request, 409)
	request["boot_id"] = snapshot["boot_id"]
	snapshot = call("PUT", p, request, 200)
	call("PUT", p, request, 409) // stale revision returns a snapshot, never Error
	release := map[string]any{"boot_id": snapshot["boot_id"], "expected_revision": snapshot["revision"], "request_id": "synthetic-schema-release", "mode": "graceful"}
	call("POST", p+"/release", release, 202)
	release["mode"] = "immediate"
	call("POST", p+"/release", release, 409) // conflicting idempotency fields
}
