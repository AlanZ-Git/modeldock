package docs

import "embed"

// Only public, source-controlled documentation is embedded. No config/state or
// filesystem-derived documentation discovery is exposed by the HTTP routes.
//
//go:embed guide/*.md control-openapi.yaml swagger.json authentication.md control-api.zh-CN.md resource-policy.md resources.md modeldock-engines.md api-reference.md configuration.md controlled-admission.md backend-environment-and-presets.md evaluator-client.md gguf-agent-tuning.zh-CN.md client-integration.zh-CN.md load-profiles-r4.zh-CN.md
var Files embed.FS
