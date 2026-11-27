# API Reference

先读[客户端接入与使用（中文）](client-integration.zh-CN.md)，确认目标服务的部署能力与权限。
OpenAI 兼容推理使用 origin + `/v1`，管理/有限控制使用 origin + `/api/v1`。

## 定制接口契约

- [有限 Router 控制 p3a/1 与可选 N1 扩展](control-api.zh-CN.md)：状态、有限操作、就绪身份、恢复、持久评测/recipe/service-use。
- [control-openapi.yaml](control-openapi.yaml)：上述扩展的机读权威；其中推理 header 约束描述 N1 模式，不代表普通上游请求一律要求 use ID。
- [资源观测](resources.md)、[owner 暂停与释放](resource-policy.md)：独立鉴权与资源口径；不能从推理成功推定已释放。
- [单配置固定合成测试](deployment-tests.md)、[N1 客户端/评测工具](evaluator-client.md)：两种测试协议，不混用保留/重试规则。

扩展的源码或 schema 存在，不等于具体环境已部署、已授权或业务质量通过；403 也不等于未部署。
完整当前机读 API：`GET /api/openapi.json`，由已有 control YAML 与旧 Swagger 转换合并（OpenAPI3.0.3，保留来源协议版本）；不是只返回旧 Swagger，也不维护第三套 schema。原 `/api/openapi/control.yaml`、`/api/openapi/legacy.json` 与 Swagger 原入口保留。后端 passthrough 的实际请求/响应依已安装引擎，不将其冒称新增受控引擎支持。`GET /api` 为版本/鉴权/软件支持目录（不证明部署可用），`GET /api/guide` 为中文标题、用途、适用引擎、稳定URL及推荐入门页。r4完整调用序列见 [发现与保存](guide/discovery-save.md)。自然语言解释仅在客户端Agent；服务API始终typed。

<a id="upstream-api"></a>

## Upstream API

以下为上游 Swagger；未包含全部定制契约，受控实例的准入/权限限制以上方扩展文档为准。

[OAD(swagger.yaml)]