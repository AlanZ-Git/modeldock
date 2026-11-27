package server

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
	"llamactl/docs"
)

// The current spec has two source authorities, not a third schema: the additive
// control YAML and the generated legacy Swagger asset. Paths in Swagger already
// include their real prefixes, so its historical basePath must not be prepended.
func currentOpenAPI() ([]byte, error) {
	control, err := docs.Files.ReadFile("control-openapi.yaml")
	if err != nil {
		return nil, err
	}
	legacy, err := docs.Files.ReadFile("swagger.json")
	if err != nil {
		return nil, err
	}
	var spec, swagger map[string]any
	if err = yaml.Unmarshal(control, &spec); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(legacy, &swagger); err != nil {
		return nil, err
	}
	paths, components := apiObject(spec["paths"]), apiObject(spec["components"])
	if paths == nil || components == nil || swagger["swagger"] != "2.0" {
		return nil, fmt.Errorf("invalid embedded API sources")
	}
	schemas := apiObject(components["schemas"])
	for name, schema := range apiObject(swagger["definitions"]) {
		schemas["legacy."+name] = adaptSwaggerRefs(schema)
	}
	for name, scheme := range apiObject(swagger["securityDefinitions"]) {
		apiObject(components["securitySchemes"])[name] = scheme
	}
	for path, value := range apiObject(swagger["paths"]) {
		item := apiObject(adaptSwaggerRefs(value))
		for method, value := range item {
			op := apiObject(value)
			if op == nil {
				continue
			}
			adaptSwaggerOperation(op)
			// Preserve public OIDC/whoami and the non-starting engine UI. Other
			// legacy operations retain real group auth, even where Swagger omitted it.
			if strings.HasPrefix(path, "/api/v1/auth/oidc/") || path == "/api/v1/auth/whoami" || path == "/llama-cpp/{name}/" {
				op["security"] = []any{}
			} else if op["security"] == nil {
				op["security"] = spec["security"]
			}
			item[method] = op
		}
		// These old Swagger entries documented a forwarding prefix, not an
		// executable root operation. Express the actual suffix as a path parameter.
		switch path {
		case "/api/v1/instances/{name}/proxy":
			path += "/{path}"
		case "/v1/":
			path += "{path}"
		}
		if strings.HasSuffix(path, "/{path}") {
			item["parameters"] = []any{map[string]any{"name": "path", "in": "path", "required": true, "schema": map[string]any{"type": "string"}, "description": "Backend-owned suffix (may contain slashes); availability and schema depend on the selected installed engine. Manager guards still apply."}}
		}
		// Some generated legacy operations omitted a required path parameter.
		// Derive only its literal template name; do not invent backend schemas.
		for _, value := range item {
			op := apiObject(value)
			if op == nil {
				continue
			}
			declared := map[string]bool{}
			for _, p := range append(append([]any{}, apiArray(item["parameters"])...), apiArray(op["parameters"])...) {
				param := apiObject(p)
				if param["in"] == "path" {
					declared[fmt.Sprint(param["name"])] = true
				}
			}
			for _, match := range regexp.MustCompile(`\{([^}]+)\}`).FindAllStringSubmatch(path, -1) {
				if !declared[match[1]] {
					op["parameters"] = append(apiArray(op["parameters"]), map[string]any{"name": match[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
				}
			}
		}
		if existing := apiObject(paths[path]); existing != nil {
			for method, op := range item {
				if existing[method] == nil {
					existing[method] = op
				}
			}
		} else {
			paths[path] = item
		}
	}
	info := apiObject(spec["info"])
	info["title"] = "ModelDock current API"
	info["version"] = "r4/2"
	info["description"] = "Combined current product API. Control/N1 source and schemas take precedence over adapted legacy Swagger. Static SOFTWARE support is not deployment availability; optional extensions and OIDC require configuration. Backend forwarding is backend-defined, not a claim of typed engine support beyond llama_cpp/strata. Natural-language interpretation belongs only to the client Agent. Protocol versions remain control p3a/1 and N1 n1/1; legacy management keeps v1 compatibility."
	spec["x-source-versions"] = map[string]any{"control": "n1/1 (control p3a/1)", "legacy-swagger": apiObject(swagger["info"])["version"], "documentation": "r4/2"}
	return json.Marshal(spec)
}

func apiObject(v any) map[string]any { m, _ := v.(map[string]any); return m }

func adaptSwaggerRefs(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, value := range x {
			if k == "$ref" {
				if ref, ok := value.(string); ok && strings.HasPrefix(ref, "#/definitions/") {
					x[k] = "#/components/schemas/legacy." + strings.TrimPrefix(ref, "#/definitions/")
					continue
				}
			}
			x[k] = adaptSwaggerRefs(value)
		}
	case []any:
		for i := range x {
			x[i] = adaptSwaggerRefs(x[i])
		}
	}
	return v
}

func adaptSwaggerOperation(op map[string]any) {
	produces := swaggerMedia(op["produces"])
	consumes := swaggerMedia(op["consumes"])
	delete(op, "produces")
	delete(op, "consumes")
	var params []any
	for _, value := range apiArray(op["parameters"]) {
		p := apiObject(value)
		if p["in"] == "body" {
			op["requestBody"] = map[string]any{"required": p["required"] == true, "description": p["description"], "content": swaggerContent(consumes, p["schema"])}
		} else {
			if p["schema"] == nil {
				p["schema"] = swaggerScalar(p)
			}
			params = append(params, p)
		}
	}
	if len(params) != 0 {
		op["parameters"] = params
	} else {
		delete(op, "parameters")
	}
	for _, value := range apiObject(op["responses"]) {
		r := apiObject(value)
		if schema := r["schema"]; schema != nil {
			r["content"] = swaggerContent(produces, schema)
			delete(r, "schema")
		}
		for _, value := range apiObject(r["headers"]) {
			h := apiObject(value)
			h["schema"] = swaggerScalar(h)
		}
	}
}

func apiArray(v any) []any { a, _ := v.([]any); return a }
func swaggerMedia(v any) []any {
	if a := apiArray(v); len(a) != 0 {
		return a
	}
	return []any{"application/json"}
}
func swaggerContent(media []any, schema any) map[string]any {
	out := map[string]any{}
	for _, m := range media {
		out[m.(string)] = map[string]any{"schema": schema}
	}
	return out
}
func swaggerScalar(p map[string]any) map[string]any {
	schema := map[string]any{}
	for _, key := range []string{"type", "format", "items", "default", "enum", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "minLength", "maxLength", "pattern", "minItems", "maxItems", "uniqueItems", "multipleOf"} {
		if v, ok := p[key]; ok {
			schema[key] = v
			delete(p, key)
		}
	}
	delete(p, "collectionFormat")
	return schema
}
