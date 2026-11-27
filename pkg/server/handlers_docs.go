package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"llamactl/docs"
	"llamactl/pkg/instance"
)

type guideTopic struct {
	Topic   string   `json:"topic"`
	Title   string   `json:"title"`
	Purpose string   `json:"purpose"`
	Engines []string `json:"engines"`
	URL     string   `json:"url"`
	file    string
}

func topic(id, title, purpose, file string, engines ...string) guideTopic {
	return guideTopic{Topic: id, Title: title, Purpose: purpose, Engines: engines, URL: "/api/guide/" + id + ".md", file: file}
}

var guideTopics = []guideTopic{
	topic("discovery-save", "入门：发现与保存加载配置", "客户端 Agent 边界、软件支持与部署能力、绑定引擎的 typed 保存。", "guide/discovery-save.md", "llama_cpp", "strata"),
	topic("query-version-restore", "全局查询、改名、版本与恢复", "按唯一名称或精确 ID 定位实际实例，保留权限并管理版本。", "guide/query-version-restore.md", "llama_cpp", "strata"),
	topic("use-inference-release", "使用、就绪、推理与释放", "完整接受→ready→调用方推理→失败处理→release 序列。", "guide/use-inference-release.md", "llama_cpp", "strata"),
	topic("delete-local-files", "单请求 PIN 删除与本地文件", "同一 DELETE 携带 PIN；单文件权威及在途快照边界。", "guide/delete-local-files.md", "llama_cpp", "strata"),
	topic("windows-gpu", "Windows 前台生命周期与 GPU", "固定配置路径、正常退出及配置/解析设备信息。", "guide/windows-gpu.md", "llama_cpp", "strata"),
	topic("sampling-limits", "短程采样与结论边界", "加载/推理新鲜度、缺失与覆盖率，不把短测当稳定性证明。", "guide/sampling-limits.md", "llama_cpp", "strata"),
	topic("authentication", "鉴权与实例权限", "管理凭据、会话及实例级授权。", "authentication.md", "llama_cpp", "strata"),
	topic("control-api", "受控 API、恢复与所有权", "boot/revision、实际进程归属与恢复规则。", "control-api.zh-CN.md", "llama_cpp", "strata"),
	topic("resource-policy", "所有者资源策略", "暂停、容量与释放策略。", "resource-policy.md", "llama_cpp", "strata"),
	topic("resources", "资源观测", "读取认证后的动态资源与观测限制。", "resources.md", "llama_cpp", "strata"),
	topic("engines", "外部引擎安装与固定身份", "部署引擎、文件固定与可用性核验。", "modeldock-engines.md", "llama_cpp", "strata"),
	topic("api-reference", "管理 API 参考", "既有实例、模型、节点与管理接口。", "api-reference.md", "llama_cpp", "strata"),
	topic("configuration", "软件配置", "管理员配置与受控部署选项。", "configuration.md", "llama_cpp", "strata"),
	topic("controlled-admission", "受控准入", "已有准入约束与可信引擎边界。", "controlled-admission.md", "llama_cpp", "strata"),
	topic("backend-environment-and-presets", "环境隔离与预设", "后端环境与原生 llama.cpp INI。", "backend-environment-and-presets.md", "llama_cpp"),
	topic("evaluator-client", "外部评估客户端", "独立评估调用与证据，不混入普通加载配置。", "evaluator-client.md", "llama_cpp", "strata"),
	topic("gguf-agent-tuning.zh-CN", "Agent 有界调优", "既有 GGUF 调优和验证边界。", "gguf-agent-tuning.zh-CN.md", "llama_cpp", "strata"),
	topic("client-integration.zh-CN", "客户端接入", "类型化接入、能力与调用序列。", "client-integration.zh-CN.md", "llama_cpp", "strata"),
	topic("load-profiles-r4.zh-CN", "r4 运行补充", "具名配置、删除、启动器与采样摘要。", "load-profiles-r4.zh-CN.md", "llama_cpp", "strata"),
}

func setupDocumentation(r chi.Router) {
	current, specErr := currentOpenAPI()
	r.Get("/api/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		if specErr != nil {
			writeError(w, 500, "documentation_unavailable", "embedded API specification unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(current)
	})
	r.Get("/api", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"documentation_version":   "r4/2",
			"protocol_versions":       map[string]string{"control": "p3a/1", "n1": "n1/1", "management": "legacy v1 (per-operation compatibility)"},
			"engine_scope":            "SOFTWARE supported engine IDs, not deployment installation or runtime availability.",
			"deployment_availability": map[string]string{"status": "unknown", "control_url_template": "/api/v1/instances/{name}/control", "authentication": "Required; read the actual target capabilities. Static support does not imply installed/ready; unresolved availability remains unknown."},
			"engines": []map[string]string{
				{"id": "llama_cpp", "parameters_url": "/api/engines/llama_cpp/parameters"},
				{"id": "strata", "parameters_url": "/api/engines/strata/parameters"},
			},
			"guide_url": "/api/guide", "guide_topics": guideTopics,
			"recommended_getting_started_url": "/api/guide/discovery-save.md",
			"openapi":                         map[string]string{"url": "/api/openapi.json", "control_url": "/api/openapi/control.yaml", "legacy_url": "/api/openapi/legacy.json"},
			"agent_boundary":                  "Only the calling Agent interprets natural-language goals. All server requests use typed structured fields; there is no server NLP endpoint.",
			"authentication":                  "These static docs disclose no instance state. Operational APIs retain existing authentication, target-instance capabilities, owner pause and ownership checks.",
		})
	})
	r.Get("/api/engines/{engine}/parameters", func(w http.ResponseWriter, r *http.Request) {
		engine := chi.URLParam(r, "engine")
		if engine != "llama_cpp" && engine != "strata" {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, 200, map[string]any{"engine": engine, "parameters": instance.EngineParameterDefinitions(engine),
			"scope":     "Complete load-profile settings. Unknown/cross-engine fields, including null, reject. CREATE or submitted loading fields require the exact engine; rename-only PUT preserves loading fields without it. Saved bindings cannot convert. Use/read/delete resolve the saved engine; an optional redundant engine must match.",
			"guide_url": "/api/guide/discovery-save.md"})
	})
	r.Get("/api/guide", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"topics": guideTopics, "recommended_getting_started_url": "/api/guide/discovery-save.md", "reading": "Fetch individual topic URLs as needed; the full current API spec is /api/openapi.json, separately on demand."})
	})
	r.Get("/api/guide/{topic}", func(w http.ResponseWriter, r *http.Request) {
		for _, topic := range guideTopics {
			if chi.URLParam(r, "topic") == topic.Topic+".md" || chi.URLParam(r, "topic") == topic.file {
				serveDocumentation(w, r, topic.file, "text/markdown; charset=utf-8")
				return
			}
		}
		http.NotFound(w, r)
	})
	r.Get("/api/openapi/control.yaml", func(w http.ResponseWriter, r *http.Request) {
		serveDocumentation(w, r, "control-openapi.yaml", "application/yaml; charset=utf-8")
	})
	r.Get("/api/openapi/legacy.json", func(w http.ResponseWriter, r *http.Request) {
		serveDocumentation(w, r, "swagger.json", "application/json; charset=utf-8")
	})
}

func serveDocumentation(w http.ResponseWriter, r *http.Request, file, contentType string) {
	b, err := docs.Files.ReadFile(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}
