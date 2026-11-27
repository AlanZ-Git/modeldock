# 发现模型并保存 typed 加载配置

入口：`GET /api` 仅返回文档版本 `r4/2`、协议版本（control `p3a/1`、N1 `n1/1`）、鉴权摘要、**软件支持的精确引擎 ID `llama_cpp`、`strata`**及直达链接，不一次返回全部文档。软件支持不代表目标部署已安装或运行可用；动态可用性须认证后读实际实例 `/control` 能力，无法确认保持 unknown。`GET /api/guide` 返回每个主题的中文标题、用途、适用引擎、稳定 URL 和推荐入门页；按需获取完整主题。完整当前机器合同为 [/api/openapi.json](/api/openapi.json)，由现有 control YAML 与旧 Swagger 转换合并，不维护第三套 schema。原 `/api/openapi/control.yaml`、`/api/openapi/legacy.json` 与 Swagger 开关/入口保留。

## Agent 与服务器边界

自然语言目标只由**调用方 Agent**理解和转成用户批准的 typed 选择。服务器不解析自然语言，不猜引擎、不提供 NLP/自动目标转换端点。请求仅使用结构化 JSON：名称是标签，不是可执行指令；例如不得把“快一点”作为 parameters。服务器照常执行鉴权、目标实例 capability、路径白名单、owner pause、资源和进程归属检查。

每个配置显式绑定一个引擎，无 `l_` / `s_` 名称前缀要求。CREATE 和更改加载参数的 PUT 必须带 `engine`；PUT 必须与已存引擎完全相同，不能转换。需要另一引擎时另存新配置。纯改名 PUT `{name,expected_version}` 保留全部加载字段并新增版本，不必带 engine；任何实际加载字段提交（即使 null/空值）仍显式要求 engine。使用/查询/删除也不必写 engine；冗余填写完全匹配的 engine 会接受，错误拒绝。名称去首尾空白后，按精确、区分大小写的名称在**同一管理器服务的所有实例和引擎**中全局唯一。服务级 `/api/v1/load-profiles?name=...`、`/{id}`、`/use` 定位实际归属实例后检查其既有权限；scoped 路由保留。手工跨实例重名的所有按名称操作409，精确ID不受歧义影响。全局占名不授予其他实例权限。

## 参数定义，不猜默认值

* `/api/engines/llama_cpp/parameters`
* `/api/engines/strata/parameters`

这些 JSON 从当前 `EngineParameters` 验证能力生成，逐项包含类型/范围/nullable/枚举、含义、单位、default、omission、null、explicit_zero、engine_support、native_mapping（format/key/encoding）及额外约束。llama.cpp原生映射直接来自现有INI schema（如context→ctx-size），Strata与实际渲染共用flag映射（context→--max-tokens，不是每请求生成上限；kv_grow=true添加--kv-grow、false移除）。不凭字段名猜原生参数/限值。Strata 的 kv_resident 离散值与验证共用一个定义。未知引擎 ID 返回404，不将 `llama.cpp`、`llama-cpp`、空值或其他框架别名猜成合法 ID。

完整 profile 的 parameters 不继承上一配置。省略/允许的 null 表示不发覆盖；Strata 保留管理员原生配置中已有的对应参数，否则使用外部引擎默认。布尔值 false、合法数字0明确保留；0不是通用的“未设置”。这不同于 control PATCH 的省略保持原覆盖。默认值未知就保持未知；batch/ubatch 组合校验的2048/512不是实际运行默认值证明。跨引擎字段连 null 也拒绝；量化 V cache 要显式 flash_attention=true。

## 完整调用示例：白名单发现 → 核验 → 保存

预条件：已安装外部引擎，目标是管理员配置的本地受控实例，恢复状态已由管理员独立核验；具有 discover、evaluate（核验）、recipe_write capability 或管理鉴权。不会请求 API 执行恢复/解除 owner 暂停。外部路径不能代替 artifact ID；旧 recipe 不自动转换。

以下为 Python3 客户端示例（**客户端工具，不是目标管理器新增依赖**）。运行前设置 `BASE`（例如 `http://127.0.0.1:8080`）、`INSTANCE`、`API_KEY_FILE`（自己的私有文件）、`ROOT_ID`（管理员白名单根 ID）、`MODEL_FILE`（精确文件名，如 `example.gguf`）、`PROFILE_NAME`（全局唯一任意标签）、`ENGINE`（上述两者之一）。不要把密钥值打印或写进 URL/命令行。

```python
import json, os, uuid
from pathlib import Path
from urllib.parse import quote
from urllib.request import Request, urlopen
base = os.environ['BASE'].rstrip('/')
p = '/api/v1/instances/' + quote(os.environ['INSTANCE'], safe='')
key = Path(os.environ['API_KEY_FILE']).read_text().strip()
def call(method, path, body=None):
    req = Request(base + path, method=method,
        data=None if body is None else json.dumps(body).encode(),
        headers={'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'})
    with urlopen(req, timeout=120) as r:
        return json.load(r)
def envelope():
    c = call('GET', p + '/inventory')  # N1 discover; administrator verifies recovery separately
    return dict(boot_id=c['boot_id'], expected_revision=c['revision'],
                idempotency_key=str(uuid.uuid4()))
engine = os.environ['ENGINE']
assert engine in ('llama_cpp', 'strata')
definitions = call('GET', '/api/engines/' + engine + '/parameters')
roots = call('GET', p + '/inventory')['roots']
root = os.environ['ROOT_ID']
assert root in roots
scan = call('POST', p + '/inventory/scans',
            dict(root_id=root, filename=os.environ['MODEL_FILE']))
assert not scan['partial'] and scan.get('next') is None, 'continue/page before selecting'
choices = [c for c in scan['candidates'] if c['name'] == os.environ['MODEL_FILE']]
assert len(choices) == 1
artifact = call('POST', p + '/inventory/verify', dict(envelope(),
                scan_id=scan['scan_id'], candidate_id=choices[0]['candidate_id']))
assert artifact['identity_level'] == 'verified' and artifact['file_state'] == 'complete'
parameters = {'context': 4096} if engine == 'llama_cpp' else {
    'context': 4096, 'pool_workers': 2, 'kv_resident': 32768, 'prefill': 'auto', 'kv_grow': False}
profile = call('POST', p + '/load-profiles', dict(name=os.environ['PROFILE_NAME'],
    engine=engine, artifact_id=artifact['artifact_id'],
    artifact_manifest_digest=artifact['manifest_digest'], parameters=parameters))
print(profile['profile_id'], profile['name'], profile['version'])
```

若扫描 `partial`，用同一 `root_id/filename/scan_id/continuation` POST `/inventory/scans` 继续；若 `next` 非 null，用 GET `/inventory/scans/{scan_id}?offset=<next>` 翻页。只对已精确选择的候选核验，不把部分扫描当完整盘点。多模态 projector 的显式选择见 [既有 control 文档](/api/guide/control-api.md) 和 OpenAPI。

Strata 还必须有管理员按 artifact digest 固定的原生配置、原生引擎与 Strata 可执行文件 pin；保存时就校验，不从 llama.cpp 参数翻译。保存不注册/启动模型、不发送测试 prompt，不要求 PIN、publish 或业务证据等级。409名称冲突不返回占用者内容；422/文件变化/缺失 pin 必须纠正明确字段或本地安装，不能跳过验证。

下一步：[查询与版本恢复](/api/guide/query-version-restore.md)、[use/ready/推理/release](/api/guide/use-inference-release.md)。
