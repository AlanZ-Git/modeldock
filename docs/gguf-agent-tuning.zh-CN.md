# GGUF 有界加载调优：官方 fit + 外部 AI Agent

此功能复用 N1 inventory、reservation、evaluation-runs、资源采样、findings 和 recipe。
它不是另一个 benchmark 服务，也不在管理端运行 AI、任意 shell 或自动下载引擎。
调优客户端运行在 **Agent 开发主机**，仅需 Python 标准库；被管理主机不新增 Python、Go 或 Node 运行依赖。
所有示例均为合成占位值，不是实际测试授权、通知回执或性能数据。

## 1. 固定引擎基线与兼容变化

- 官方 [v1.0.0 发布说明](https://github.com/ggml-org/llama.cpp/releases/tag/v1.0.0)。
- annotated tag 对象：`a6d1a74dbebce3a16f4f2ceddbf38c21a08d8674`；解引用后的源码提交为
  [`b1b770d90d94cad9e9ea5b993bdbc383a522fb28`](https://github.com/ggml-org/llama.cpp/tree/b1b770d90d94cad9e9ea5b993bdbc383a522fb28)。
  **不要把 v1.0.0 release 的 `target_commitish` 当成最终 tag 提交**。
- 官方二进制资产：[b12359](https://github.com/ggml-org/llama.cpp/releases/tag/b12359)。例如 Windows CUDA 12.4
  [程序 ZIP](https://github.com/ggml-org/llama.cpp/releases/download/b12359/llama-b12359-bin-win-cuda-12.4-x64.zip) 和
  [配套 runtime ZIP](https://github.com/ggml-org/llama.cpp/releases/download/b12359/cudart-llama-bin-win-cuda-12.4-x64.zip)。
  管理员按实际驱动、架构和官方资产校验值选取完整分发包，不自动替换系统驱动或 DLL。
- 该构建的 `--version` 可能显示 `1.0.0-dev`、build `12359`、commit `b1b770d90`；不能只按版本文本判定不匹配，
  也不能仅凭文本证明二进制来源。`nvidia-smi` 的 CUDA Version 表示驱动支持的 API 上限，不证明安装了对应 toolkit。

普通 llama.cpp 实例的 argv 适配包括：

- `defrag_thold` / `dt` 已移除；即使 JSON 中为 0/null 也拒绝，不悄悄丢弃已声明配置。
- 上游独立的 `--mmap/--no-mmap/--mlock/--direct-io/--no-direct-io` 改为
  `--load-mode auto|none|mmap|mlock|mmap+mlock|dio`。
  现有无歧义布尔配置仍可读取并转换：`no_mmap=true → none`、`mmap=true → mmap`、
  `mlock=true → mmap+mlock`、`mlock=true + no_mmap=true → mlock`、`direct_io=true → dio`、
  `no_direct_io=true → auto`。冲突组合以及新旧配置混用明确报错。
- 已移除的 vocoder、旧 draft context/spec 参数及旧 FIM 选项拒绝；`fim_qwen_1_5b_default`
  发出正确的 `--fim-qwen-1.5b-default`，不是把小数点改成连字符。
- 普通实例仍沿用原配置/argv 通道；受控实例仍拒绝 raw argv、`extra_args`、原始 INI 和不可信 `LLAMA_*`。
  这里不扩建“所有上游参数平台”。

受控测量 preset 每个模型固定 `fit = off`、`parallel = 1`、`context-shift = off`。
Router 的 `/models`、load/unload、目标 `/props?model=...&autoload=false` 仍使用精确模型身份，
必须有正确 `model_alias`、单 slot 和正 `n_ctx`；顶层 Router dummy props 不是模型就绪证据。
生成结果也必须回显同一模型。实际 context 允许上游向上对齐，但不得低于声明目标，原值与实际值均保留。

KV 白名单为 `f32/f16/bf16/f8_e4m3/q8_0/q4_0/q4_1/iq4_nl/q5_0/q5_1`。
这是固定版本的语法能力，**不是所有模型、K/V 组合和设备均支持的保证**。
量化 V 还要求显式 `flash_attention=true`；这只是保守前置条件，实际加载/生成仍可失败并保留失败证据。

## 2. 管理端准备与权限

管理员在现有本地配置中声明以下字段（路径/摘要均为占位值，不接受远程请求覆盖）：

```yaml
n1:
  instance: router
  roots:
    approved: /approved/models
  engine_identity: llama.cpp-b12359-b1b770d90
  fit_command: /approved/llama/llama-fit-params
  fit_sha256: REPLACE_WITH_SHA256_OF_THE_LOCAL_EXECUTABLE
```

Windows 使用管理员批准的绝对 `.exe` 路径和同目录可信依赖。管理员负责来源、权限、整个引擎目录及替换期间的隔离；
SHA 固定不是独立远程版本证明，也不是对本地管理员替换文件的原子执行保证。
未配置、摘要不符、平台不支持 owned-tree 或 projector 候选等情况明确不支持，不回退到 shell 或近似“fit”。
GET capability 不执行程序，只读取本地文件并核对有界摘要。

实例须已满足[受控准入](controlled-admission.md)并处于可验证的停止状态；不得借调优恢复日常 owner。
先按 [N1 协议](control-api.zh-CN.md#n1)扫描、verify 并 register 被批准的 artifact；远程只有 artifact ID/digest，不能传模型路径。
为能显式恢复，调优前该 artifact 必须已在受控映射中。
外部 Agent key 最小能力为目标实例的 `discover/evaluate/recipe_write`；预检另加 `observe`。
不需要 controller、recipe_publish、service_use 或推理入口权限。少授任何能力都不会被调优客户端自动补齐。

真实运行前必须有当次资源/共载评估、真实已送达通知及授权；可复用 evaluator 的 `preflight.py`。
示例中的预算是工程示例而非用户阈值。owner pause、能力撤销、清理未知、身份不符始终阻止工作；
不会停止外部进程来腾显存。

## 3. API 边界

以下省略 `/api/v1/instances/{name}/`；完整 schema 见 [OpenAPI](control-openapi.yaml)。

| 路径 | 用途 |
|---|---|
| `GET fit` | `available/reason/source_commit/build/engine_identity/parameters/limitations/configuration`；需要 evaluate |
| `POST evaluation-runs` + `fit:{gpu_free_margin_mib:N}` | 自动派发一次官方 fit；只有一个显式正 context 候选、一个 request，bytes 至少 65536，不允许 attempts |
| `GET evaluation-runs/{id}` | 持久 `fit_suggestion` 事件：state、error_code、deployment 或 null、margin、`proof:estimate_only`、cleanup_state、source_commit |
| 普通 evaluation-runs + attempts | 不可变单候选实际加载/请求测试，回执含 context_proof、真实 timings 和分阶段资源证据 |
| `POST evaluation-runs/{id}/restore` | 从服务端已冻结 manifest 的 original_configuration 恢复；仅标准 boot/revision/key envelope |

fit 只调用管理员固定程序，argv 为 `-m` 批准模型、`-c` 显式 context、`--fit-target` MiB 余量，
以及已白名单化的 batch/ubatch/threads/KV/flash-attention；不接收命令、路径、任意字符串参数。
stdout 只接受固定版本的单行 `-c N -ngl N`，可选整数 `-ts`、带引号 `-ot`。
该版本 fit 无需调整时可能保留 `-ngl -1`（auto）；解析时仅将这个确切哨兵转换为显式 `gpu_layers:999`，context 不变。
关闭 fit 后，官方加载器将负值解释为全部层（含输出层）；该固定版本最多 512 层，因此 999 等价且可由现有 N1 白名单实测。
这不是重新启用自动 fit，也不是显存保证；其他负值仍拒绝，远程候选仍只接受 0..999。
placement 仅支持固定四类 FFN pattern 模板及 CPU/CUDA0..15；新/未知输出显式失败，不执行它。
stdout/stderr 各最多 64 KiB，stderr、原始 argv、模型路径不进入公开运行证据。
fit 与测量共享全局 reservation/owner permit、期限和 owned-tree 清理；未确认清理不得派发下一项。

每个 accepted evaluation manifest 都保存脱敏的原配置（参数、目标、recipe/digest、映射摘要），SQLite 是事实权威。
restore 不接收客户端快照，要求映射未变、没有活跃 reservation、实例/进程树/端口/preset 已验证停止，正常 CAS 与持久化成功后递增 revision。
它**只改配置**，不加载/启动、不恢复 owner、不发布 recipe，也不把历史 run 当成可重放任务。

## 4. 可运行的外部 Agent 客户端

在仓库根目录运行；私有 spec、session、输出和 key 不得加入 Git。认证由调用主机的环境提供：
`LLAMACTL_API_KEY`，以及选择外部 AI 传输时的 `TUNING_AI_ENDPOINT/TUNING_AI_MODEL/TUNING_AI_KEY`。
`TUNING_AI_ENDPOINT` 是完整 chat-completions URL，不是 API 根 URL；远程传输应使用 HTTPS。
无自动代理、重定向或认证转发。管理端不保存 AI key。

### 4.1 获取被批准的 artifact 身份

已登记的 artifact 可直接复用现有 ID/digest。初次准备可在 Agent 主机运行以下模块调用；
`approved` 和 `synthetic.gguf` 是管理员批准 root ID 与单文件名的占位值，不是远程绝对路径：

```python
import os
from tools.evaluator.evaluator import Client
c = Client('http://127.0.0.1:8080', 'router', os.environ['LLAMACTL_API_KEY'])
scan = c.call('POST', 'inventory/scans', {'root_id': 'approved', 'filename': 'synthetic.gguf'})
assert len(scan['candidates']) == 1  # partial/多候选须显式分页/选择，不能猜
item = scan['candidates'][0]
a = c.call('POST', 'inventory/verify', dict(c.envelope(),
           scan_id=scan['scan_id'], candidate_id=item['candidate_id']))
c.call('POST', 'inventory/register', dict(c.envelope(), artifact_id=a['artifact_id']))
print(a['artifact_id'], a['manifest_digest'])
```

传输结果不明时保留原 envelope/key 并先查服务端记录，不重复生成 register 请求。
本段仅用于明确授权的初次准备；正常调优复用既有登记。

### 4.2 显式 spec

复制 [tune-spec.example.json](../tools/evaluator/tune-spec.example.json) 到私有目录，填入已验证 ID/digest、
真实通知引用/毫秒 `not_before`、允许的资源预算与合成请求。完整字段：

- `mode: fixed_speed`：所有 trial 的 context 必须等于 `target_context`，固定目标的实际解码速度比较，不能以缩 context 冒充提速。
- `mode: context_search`：Agent 只能在 `context_bounds` 内选 context；baseline 的 context 等于 target_context。
  必须声明 `gpu_devices`，推荐需 load 和 inference 两阶段都有完整新鲜采样，且各设备 observed minimum 不低于 `gpu_free_margin_mib`。
- `max_trials` 是实际测量数（含 baseline，1..16），另有一次 fit；总 wall 最多 7200s、单 attempt 最多 1800s、cleanup 1..30s。
  tokens 是输出上界的保守预留，fit 占 1；bytes 是输出预留，fit 占 65536，每次测量最多 1 MiB。
  输入另受 spec 512 KiB、服务端请求体/fixture 限额约束，不把输出 token 预算误称输入 token 计数。
- `request/fixture` 在整次调优中固定；Agent 只能返回新 deployment 或 stop，不能改提示词、预算、路径或执行参数。

例如 context_search 可将例子改为 `"mode":"context_search"`、`"context_bounds":[2048,8192]`、
`"gpu_devices":[0]`，target/baseline 仍为 4096。未知 GPU 指标不会变成 0 或“余量满足”。
fixed_speed 中设备采样可用于解释；其推荐资格按固定 context 的实测速率，不把 fit margin 当实测内存保证。

```sh
python3 tools/evaluator/tune.py --url http://127.0.0.1:8080 --instance router \
  --directory /private/tune-session start /private/spec.json
python3 tools/evaluator/tune.py --url http://127.0.0.1:8080 --instance router \
  --directory /private/tune-session step
```

`start` 只检查能力并保存不可变 spec；`step` 首先做官方 fit、baseline 实测，然后输出
`observation` 和 `observation_digest`。后续每个 step 最多执行一个已选候选。
结果包括失败、真实速率/null 原因、context proof、分阶段 GPU 余量和官方 fit；不会导出提示词、生成正文、私有路径、key 或原配置映射。

### 4.3 任意外部 AI Agent 的 step/decide 合约

把 **observation** 交给真正的外部 Agent，要求其读证据并输出下列两种严格 JSON 之一。
这些只是形状示例，不是内置选择策略，也不应将示例决策无脑循环：

```json
{"action":"trial","reason":"根据结构化实测解释这一次 context/速度/KV/内存权衡","deployment":{"context":4096,"gpu_layers":20,"flash_attention":true,"kv_type_k":"f16","kv_type_v":"f16"}}
```

```json
{"action":"stop","reason":"没有改善或证据不足；保留所有失败和未知项","recommend_index":null}
```

`recommend_index` 也可为满足证据门槛的已测 trial 的零起始索引；不能推荐未测 fit suggestion。
Agent 只能使用 capability 中的键/类型/范围；placement 字符串只能逐字复用官方 fit 建议，不可自造 regex。
调用时绑定同一个 observation digest，防止过期决策：

```sh
python3 tools/evaluator/tune.py --directory /private/tune-session decide \
  /private/agent-decision.json --observation-digest OBSERVATION_SHA256
python3 tools/evaluator/tune.py --directory /private/tune-session step
python3 tools/evaluator/tune.py --directory /private/tune-session persist
```

每个命令都应传相同 `--url/--instance`（省略时使用示例默认 loopback/router）。
也可由真实 Agent 宿主直接调用模块，避免中间文件：

```python
from tools.evaluator.tune import Tuner
with Tuner(c, '/private/tune-session').exclusive() as tuner:
    tuner.start(private_spec)
    result = tuner.drive(external_agent_callback)  # callback(observation) -> 严格 decision dict
```

不提供 callback 时，客户端没有“假 AI”或自动最优选择器。

### 4.4 显式选择 OpenAI-compatible AI 传输

在 Agent 主机通过安全方式提供环境变量（不要把 key 写到 shell 历史或仓库）。选择自己的实际模型 ID。
以下命令的 `--export-to-ai` 表示明确同意向配置的服务发送结构化实测证据；发送前检查服务隐私政策，
run IDs、部署参数与性能本身也可能敏感。客户端不额外发送私有 prompt/正文：

```sh
python3 tools/evaluator/tune.py --url http://127.0.0.1:8080 --instance router \
  --directory /private/tune-session run --export-to-ai
```

每次由外部 AI 读取新 observation，再选择 trial 或 stop；响应有 64 KiB/2048 token 上界、有限 timeout，
不接受 tool/shell。畸形、越界或过期响应直接失败，不换个规则继续“优化”。
无真实 AI 服务调用的本地 mock 测试只能证明协议链路，不能称为实际 AI 调优验证。

## 5. 结论、恢复、取消与证据解释

`status` 查看私有 session；`persist` 把结论上传到现有 findings（包含无改善/无推荐），
有合格推荐时才创建普通 draft recipe，并 **GET 精确 recipe ID/version，核对 digest 和内容后** 才标记保存成功。
这不会 publish、load 或替换当前配置；要投入使用须另行授权现有 recipe 流程。
无推荐时保留 `trial_index:null`，不伪造 recipe。`improvement_observed:false/null` 分别表示未改善/无法比较，
即便为 true 也只是本次合成测量的方向性结果，没有全局最优或量化无损结论。

```sh
python3 tools/evaluator/tune.py --directory /private/tune-session status
python3 tools/evaluator/tune.py --directory /private/tune-session restore
```

restore 使用首次 fit run 的服务端原配置快照；须停止且 owner 允许，成功仍保持停止。
重复命令使用缓存的相同 envelope/key，不重做历史测量。若 boot/revision/mapping 已变，先检查状态，
不能改旧 checkpoint 来绕过 CAS；需要显式新的当前 envelope 才能请求配置恢复。

取消正在运行的 trial/fit：先停止外部 Agent 驱动进程，查私有 `fit.json` 或 `trial-N.json` 的 run_id，
使用已有 `evaluator.py ... cancel RUN_ID`（或同一 scope 的 `POST evaluation-runs/{id}/cancel`），
轮询到 frozen 且 cleanup_state=released。cancel 仅收束该 run，不代表授权后续候选。
不要自动重启 drive；若要结束整次调优，检查服务端事实后显式 restore 原 fit run，或在仍有预算的 decision 阶段让 Agent stop。
中断时也可直接对首次 fit run 的 `/restore` 发当前标准 envelope；先私有保存 envelope，重试复用同一 key，
不能传自造配置快照。owner pause 仍有最高优先级，不为恢复而解除。

每次 server run/attempt 都有有限期限；客户端在派发前检查原总截止时间是否容得下完整 run/attempt，
重启不重新计时，不盲重放丢失的 POST。已接受工作只查历史/回执；清理未知保持 admission 阻塞并走已有管理员恢复。
超出预算强制结束为显式 budget 结论，不在没有 Agent 决策时自行挑“最好”候选。清理、网络对账和保存证据可能晚于测量截止。
单 session 用 `caller.lock` 防并发；崩溃留下锁须人工确认无活跃调用再处理，不能自动抢锁。
recipe POST 响应不明会停止并要求检查目录，绝不自动新建重复 recipe；若已取得创建 receipt 而 GET 失败，重复 persist 只重做 GET。

必须区分四层事实：

1. fit：估算 placement，不是加载或显存保证。
2. load_verified：同一模型目标 props 与实际 context，不能证明长请求已运行。
3. inference_verified：实际请求成功；速率来自上游 timings，未知为 null + metric_reasons，duration 不含加载。
4. target_length_verified：在禁用 context shift 的同一请求中，实际 usage 达到目标 token 长度；短 smoke 不会置 true。
   即便为 true 也不是业务质量或所有 token 长度/共载条件的稳定性证明。

context_search 推荐表示“该配置加载并完成合成请求，观测采样满足声明余量”，不是全长容量认证。
资源 minimum 是完整新鲜样本的观测最小值，不是连续显存下界；无样本、缺阶段、过期样本均未知，不能用 fit 输出补齐。

## 6. 本地可复现验证

```sh
python3 -m unittest discover -s tools/evaluator/tests -v
go test ./pkg/server -run 'TestN1Fit|TestN1PythonTuningHTTPFixture' -count=1 -timeout=120s
go test ./pkg/instance -run 'TestFit|TestRunFit|TestTargetProps|TestN1Configuration|TestN1Generation' -count=1
```

HTTP fixture 使用隔离 SQLite、合成 GGUF、合成 Router/fit 进程和 mock Agent HTTP，覆盖两种模式、
真实 API/串行测量/保存/精确读回/显式恢复；不是实际模型、真实 AI、Windows GPU 或浏览器验收。
