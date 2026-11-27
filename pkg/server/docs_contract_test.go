package server

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"llamactl/docs"
	"llamactl/pkg/instance"
)

func TestAPIDiscoveryTopicAndEngineParametersHTTP(t *testing.T) {
	doc := readControlAPI(t)
	f := newN1Fixture(t)
	get := func(path string, status int, contentType string) []byte {
		t.Helper()
		r, err := f.front.Client().Get(f.front.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != status || !strings.HasPrefix(r.Header.Get("Content-Type"), contentType) {
			t.Fatalf("GET %s: %d %s: %s %v", path, r.StatusCode, r.Header.Get("Content-Type"), b, err)
		}
		return b
	}
	var directory struct {
		Engines []struct {
			ID         string `json:"id"`
			Parameters string `json:"parameters_url"`
		} `json:"engines"`
		GuideURL       string            `json:"guide_url"`
		Topics         []guideTopic      `json:"guide_topics"`
		Boundary       string            `json:"agent_boundary"`
		Documentation  string            `json:"documentation_version"`
		Protocols      map[string]string `json:"protocol_versions"`
		EngineScope    string            `json:"engine_scope"`
		Availability   map[string]string `json:"deployment_availability"`
		Authentication string            `json:"authentication"`
		Recommended    string            `json:"recommended_getting_started_url"`
		OpenAPI        map[string]string `json:"openapi"`
	}
	b := get("/api", 200, "application/json")
	if json.Unmarshal(b, &directory) != nil || len(directory.Engines) != 2 || directory.GuideURL != "/api/guide" || !strings.Contains(directory.Boundary, "Only the calling Agent") {
		t.Fatalf("not an explicit lightweight directory: %s", b)
	}
	if len(b) > 16000 || strings.Contains(string(b), "openapi: 3") || strings.Contains(string(b), "validation") {
		t.Fatal("directory bulk-embeds schema/docs")
	}
	if directory.Documentation != "r4/2" || directory.Protocols["control"] != "p3a/1" || directory.Protocols["n1"] != "n1/1" || !strings.Contains(directory.EngineScope, "SOFTWARE") || directory.Availability["status"] != "unknown" || directory.Availability["authentication"] == "" || directory.Authentication == "" || directory.Recommended != "/api/guide/discovery-save.md" {
		t.Fatal("missing versions/auth/software-vs-runtime/getting-started metadata", directory)
	}
	for _, link := range directory.OpenAPI {
		get(link, 200, "")
	}
	get(directory.Recommended, 200, "text/markdown")
	for idx, engine := range []string{"llama_cpp", "strata"} {
		if directory.Engines[idx].ID != engine || directory.Engines[idx].Parameters != "/api/engines/"+engine+"/parameters" {
			t.Fatal("guessed engine ID or missing direct link", directory.Engines)
		}
		var definitions struct {
			Engine     string                                  `json:"engine"`
			Parameters map[string]instance.ParameterDefinition `json:"parameters"`
		}
		b := get(directory.Engines[idx].Parameters, 200, "application/json")
		doc.response(t, "GET", "/api/engines/{engine}/parameters", 200, b)
		if json.Unmarshal(b, &definitions) != nil || definitions.Engine != engine {
			t.Fatal(string(b))
		}
		want := instance.EngineParameters(engine)
		if len(definitions.Parameters) != len(want) {
			t.Fatal("parameter definitions drifted from validator", engine)
		}
		for name, spec := range want {
			spec.INI = "" // internal rendering key is deliberately not public JSON
			d, ok := definitions.Parameters[name]
			if !ok || !reflect.DeepEqual(d.Validation, spec) || d.NativeMapping.Key == "" || d.NativeMapping.Format == "" || d.NativeMapping.Encoding == "" || d.Meaning == "" || d.Unit == "" || d.Default == "" || d.Omission == "" || d.Null == "" || d.ExplicitZero == "" || len(d.EngineSupport) == 0 {
				t.Fatalf("incomplete/drifted definition %s.%s: %+v", engine, name, d)
			}
		}
		if engine == "strata" && !reflect.DeepEqual(definitions.Parameters["kv_resident"].AllowedValues, []int64{32768, 49152, 65536}) {
			t.Fatal("Strata integer choices missing")
		}
	}
	for _, engine := range []string{"llama.cpp", "llama-cpp", "vllm", "mlx", "unknown"} {
		get("/api/engines/"+engine+"/parameters", 404, "text/plain")
	}
	var guide struct {
		Topics      []guideTopic `json:"topics"`
		Recommended string       `json:"recommended_getting_started_url"`
	}
	if json.Unmarshal(get("/api/guide", 200, "application/json"), &guide) != nil || !reflect.DeepEqual(guide.Topics, directory.Topics) || len(guide.Topics) < 6 {
		t.Fatal("guide is not a linked topic directory")
	}
	if guide.Recommended != directory.Recommended {
		t.Fatal("guide missing recommended entry")
	}
	for i, topic := range guide.Topics {
		if !regexp.MustCompile(`[\p{Han}]`).MatchString(topic.Title) || topic.Purpose == "" || len(topic.Engines) == 0 || topic.URL != "/api/guide/"+topic.Topic+".md" {
			t.Fatal("incomplete Chinese topic metadata", topic)
		}
		for _, engine := range topic.Engines {
			if engine != "llama_cpp" && engine != "strata" {
				t.Fatal("unsupported topic engine", topic)
			}
		}
		b := get(topic.URL, 200, "text/markdown")
		if !strings.HasPrefix(string(b), "#") {
			t.Fatal("not individually readable Markdown", topic.URL)
		}
		if i < 6 && (!strings.Contains(string(b), "```") || len(b) < 1200) {
			t.Fatal("topic lacks callable sequence/example", topic.URL)
		}
		if i < 6 {
			for _, m := range regexp.MustCompile(`\]\((/api/[^)#]+)`).FindAllStringSubmatch(string(b), -1) {
				get(m[1], 200, "")
			}
		}
	}
	get("/api/guide/not-a-topic.md", 404, "text/plain")
	get("/api/guide/synthetic-config.yaml", 404, "text/plain")
	get("/api/guide/..%2Fgo.mod", 404, "text/plain")
	get("/api/guide.md", 404, "text/plain") // no superseded all-in-one default
	for _, file := range []struct{ path, source, contentType string }{
		{"/api/openapi/control.yaml", "control-openapi.yaml", "application/yaml"},
		{"/api/openapi/legacy.json", "swagger.json", "application/json"},
	} {
		want, err := docs.Files.ReadFile(file.source)
		if err != nil || string(get(file.path, 200, file.contentType)) != string(want) {
			t.Fatal("on-demand OpenAPI not retained", file.path, err)
		}
	}
	code, _ := f.call(t, "", http.MethodGet, "/api/v1/instances/router/load-profiles", nil)
	if code != 401 {
		t.Fatal("public static documentation relaxed operational auth", code)
	}
}
