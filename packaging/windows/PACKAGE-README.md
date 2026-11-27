# ModelDock Windows r4-portable2 · 解压根就是正式运行根

管理器版本 **0.1.0-integration-r4-portable2**。提供具名 LOAD 配置、一次请求 PIN 删除、固定启动器、GPU 选择与短程采样。详见 [r4 中文操作说明](docs/load-profiles-r4.zh-CN.md)。跨编译与离线检查不代表 Windows / GPU 运行验证；具体范围见发布说明。

**只需告诉当地 Agent：请在当前解压目录按 [LOCAL-AGENT.zh-CN.md](LOCAL-AGENT.zh-CN.md) 完成首配并正式运行。** 用户选定的解压根就是正式部署根；exe、`config/modeldock.yaml`、默认 `state/`/日志原位，不另复制到 app/verify/releases/current。当地 Agent 依据本次正式使用许可生成私有配置、登记受控实例和 N1 白名单，用 `Start-ModelDock.cmd` 正常启动。无需用户手工写技术配置；没有默认密钥/PIN，不安装服务/自启。旧目录与外部引擎保留。

**Agent/API 按需入口：** `GET /api` 含文档/协议版本、鉴权摘要、软件支持的准确引擎 ID `llama_cpp`、`strata` 及直达参数链接 `/api/engines/{engine}/parameters`（含原生 INI/Strata 映射与限制）。软件支持不等于本机已安装/运行可用；后者须认证读取实际目标能力，无法确认保持 unknown。`GET /api/guide` 返回中文标题、用途、适用引擎、稳定URL与推荐入门页，按需读取六个完整主题示例。完整当前机读 API 为 `/api/openapi.json`（复用 control YAML 与旧 Swagger 转换合并）；原 `/api/openapi/control.yaml`、`/api/openapi/legacy.json` 保留，不默认一次灌入全部文档。自然语言目标只由调用方 Agent 理解，服务器仅接收类型化结构字段，不提供 NLP 端点。离线主题在 [docs/guide](docs/guide/discovery-save.md)。

配置名在同一管理器服务所有实例、所有引擎之间全局唯一，无 `l_`/`s_` 前缀要求。CREATE或提交加载字段显式要求engine；纯改名PUT `{name,expected_version}` 保留加载字段并新增版本，无需engine，绑定不能转换。按准确ID/全局唯一名称的查询/use/delete/rename可省略engine；冗余匹配接受，错误拒绝。服务级 `/api/v1/load-profiles?name=...`、`/{id}`、`/use` 解析实际归属后检查该实例既有权限，原scoped路由保留；没有目标授权仍拒绝。手工跨实例重名使所有按名称查询/use/delete409，ID仍确定。每次DELETE在同一JSON中带PIN，无预检。多受控目标仍共享同一单引擎进程树准入保护。

保留固定推荐 Release，不增加首次启动弹窗、下载器或自动安装功能。包修订 r4-portable2；程序从同一公开源码重新构建，准确来源见 provenance/components.json。
`--help`/`-h` 安全打印帮助，`--version` 打印版本后退出；未知参数及组合参数
报错 exit 2，不加载配置、不建库、不监听。无参数仍按配置启动前台服务。
正式版 `version: 1.0.0-dev (build 12359, commit b1b770d90)` 与旧格式均可识别，
只记录实际报告的 build/短 commit，unknown/mismatch 继续仅提醒。
创建请求不要求 Origin；准确 JSON/Windows 示例见下文。
包内有管理器、网页、可选外部调优客户端及说明，
**不包含引擎、模型、驱动、CUDA/VC 运行库、凭证或日常数据库**。

## 第一次使用：先选一种接入方式

1. **已有可用引擎：** 提供实际 `llama-server.exe` 的绝对路径，直接引用，
   不强制搬迁或复制。电脑中原有的其他版本保持不动。
2. **已有新版本压缩包：** 将引擎及其配套运行库解压到全新的版本目录，
   再配置实际程序路径。可以自行解压，也可以使用下方指令交给当地 Agent。
3. **还没下载：** 从下方固定版本的官方 Release 页面选择适合硬件的文件。
   只准备要用的引擎；不要因为支持多个框架就把它们全部安装。

建议目录示例（可换盘符或位置，不是必须照搬）：

```text
D:\LLM\modeldock\      用户自选的本包解压根，即正式运行根
  modeldock.exe
  Start-ModelDock.cmd
  config\modeldock.yaml  当地生成的私有配置
  state\                数据库、具名加载配置、实例与日志
<用户提供的外部引擎目录>\llama-server.exe  及配套 DLL，直接引用
<用户提供的外部模型目录>\example.gguf    直接引用
```

也可以在本包目录下另建 `engines\<版本>\`，但不要将引擎文件直接混进
管理器根目录。管理器升级时保留引擎和数据；引擎升级新增版本目录，不覆盖混装。
多个模型/配置可以引用同一份引擎文件；模型文件继续引用原位置，无需再复制。
所有路径都指**运行 ModelDock 的 Windows 主机**，不是远程打开网页的电脑。

**当前引导通过 README 和 AGENTS 提供，软件不会自动弹出向导、扫描全盘、
解压或切换引擎。** 配好绝对路径后按后文启动；保存路径不等于模型已就绪。

### 复制给 Windows 当地 Agent

填入已知位置；若引擎已经解压，提供程序路径即可，不必再给 ZIP。

```text
请按本包 LOCAL-AGENT.zh-CN.md、README.md 和 AGENTS.md 完成首配并正式运行，不修改产品代码。
ModelDock 包/解压目录：<填写本机路径>
引擎类型：<llama.cpp 或 Strata>
引擎 ZIP 与配套运行库 ZIP：<填写已下载文件路径；已有程序可不填>
或已有引擎程序：<填写程序绝对路径>
正式运行根：上面已经选定的解压目录，不另建运行根

允许在当前解压根生成新私有正式配置/状态、登记实例并用正常启动器运行；已有可信引擎和模型原位引用。
无运行冲突时可作有界版本/帮助检查。不自动下载或安装系统依赖。
模型短任务遵循我本次明确许可；未覆盖时只启动管理器，不擅自加载/GPU推理。
只定向检查我提供的位置，缺关键输入时一次问清，不扫描整个硬盘。

先核管理器包的独立 SHA256 和 manifest；引擎按对应官方版本校验。
推荐版本的摘要不能用于另一个版本；没有可信摘要时如实说明来源核验缺口，
不把本地计算出来的摘要冒称官方认证，不执行来源不明的程序。
检查压缩包路径，拒绝路径逃逸/危险链接；解压到新版本目录，定位真实程序，
保持同一构建的引擎与 DLL 配套，不从旧环境随意补 DLL、不覆盖已有文件。
已有可用程序则直接引用，除非我要求复制。配置绝对路径，不依赖系统 PATH；
核实例 command override，避免它仍指向旧程序。不要复制或打印认证密钥。

llama.cpp b12359 + CUDA13.5 仅推荐；其他版本或探测不到版本只提醒，
不要求版本解锁或强制升级。Strata 依其专用接入合同，不把 GUI/安装器当作服务程序。
不改变旧安装/日常数据库/驱动/服务/自启动/防火墙，不停止无关程序。
遇到真实依赖或权限缺口只暂停受影响步骤，说明具体原因。

最后给我实际引擎路径、版本或 unknown、配置位置、缺失依赖及准确启动方式。
区分“路径已配置”“程序可执行”“模型推理通过”；没有执行的不得写通过。
```

## Windows 首选引擎 / 版本边界

管理器版本为 **0.1.0-integration-r4-portable2**，不是 CUDA 版本。首选独立引擎为
**llama.cpp b12359 / CUDA13.5**（适配源码与 v1.0.0 同为
`b1b770d90d94cad9e9ea5b993bdbc383a522fb28`）。管理器版本、引擎 build/commit、
引擎包 runtime、驱动支持的 CUDA 分别记录；`nvidia-smi` 的 CUDA 数字不证明
Toolkit 或实际加载的 DLL。已有可用驱动不要求重装，不编造驱动编号。

以下两个官方软件资产是推荐/参考组合，不是准入白名单；用户选择其他实际可运行的
llama.cpp build/CUDA runtime，或无法探测版本时，仅提示推荐差异/兼容未验证，
不因此禁止启动/推理，不增加强制确认或解除限制。真实参数/接口报错、资源/owner/
进程归属和工件完整性检查仍保留，Strata 的独立接口/工件约束不变。不自动追 latest。
测量记录使用实际报告的身份（或 unknown）及本地程序/runtime证据，不将推荐身份
填成实测身份；N1 显式配置的证据身份也应对应实际环境。

### 本包随附的推荐版本与官方 Release

| 组件 | 本包参考版本 | 固定版本 Release / 用途 |
|---|---|---|
| llama.cpp | b12359；Windows NVIDIA 参考 CUDA13.5 | https://github.com/ggml-org/llama.cpp/releases/tag/b12359 ｜日常推理，下面列出配套两份 ZIP |
| Strata（可选） | v0.2.16 适配参考 | https://github.com/Niko1221/Strata/releases/tag/v0.2.16 ｜按专用前台服务接入，不能假定 GUI 安装包等于所需服务入口 |
| llmfit（可选，非推理引擎） | v1.1.20 版本参考 | https://github.com/AlexsJones/llmfit/releases/tag/v1.1.20 ｜硬件/模型建议，不是使用 llama.cpp 的前置 |

不使用 `latest` 替换本包参考。仅配置需要的组件；AMD/CPU等环境从同一
Release 选择相应构建，不套用 NVIDIA CUDA 包。Strata 的前台程序、原生引擎、
配置及必要运行环境按 [引擎说明](docs/modeldock-engines.md#local-administrator-setup)
准备；下载/解压并不代表该链路已配置或真机验证。
llmfit 版本号只用于定位发布页；其 v1.1.20 Release 提交与本包记录的源码参考
不是同一提交，不能将版本页链接当作已核二进制兼容证明。保留原有来源记录。

llama.cpp 推荐组合的准确下载与校验信息：

- https://github.com/ggml-org/llama.cpp/releases/download/b12359/llama-b12359-bin-win-cuda-13.5-x64.zip
  — SHA256 `1de9ca1ff408d6e348ea0007c6880ad2393311a02e7799bcde26dc16daef03dd`
- https://github.com/ggml-org/llama.cpp/releases/download/b12359/cudart-llama-bin-win-cuda-13.5-x64.zip
  — SHA256 `c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba`

使用 PowerShell `Get-FileHash -Algorithm SHA256` 分别核验后，解压到全新独立
引擎目录，配套 cudart DLL 与引擎 DLL 按归档布局放在 `llama-server.exe` 所在
目录，禁止混用旧 CUDA13.4 DLL；保留旧引擎目录/配置用于显式回退。
例如私有 YAML（示例路径，不是实际安装位置）：

```yaml
backends:
  llama-cpp:
    command: '"C:\Model Engines\llama-b12359-cuda13.5\llama-server.exe"'
    args: []
    environment: {}
    docker:
      enabled: false
```

`command` 仅为可带一对引号的绝对程序路径，不是 shell/整行参数；无需改系统
PATH、盘符、服务或驱动。正常管理器/WebUI/Windows Agent **不需要 Go、Node、
C 编译器、CUDA Toolkit 或 Python**。缺失的必要 VC++ x64 runtime 应准确报告，
不自动安装。完整最小 Windows Agent 验证流程及依赖边界见
[引擎说明](docs/modeldock-engines.md#windows-x64--preferred-b12359--cuda-135)。

控制页将 **adaptation baseline** 与 **configured-executable observation** 分开。
普通刷新不运行探测；管理员显式点击 Probe configured executable version（或
`GET .../control?probe_engine=true`）只执行配置程序 `--version`，未知/不匹配如实
显示。这不是正在运行进程的证明，不证明 runtime/driver/GPU，也不改旧 recipe/
evaluation 身份。三个 backend version/devices/help 探测全局配置程序，不回退
PATH 中另一个引擎；实例观察则遵循本实例 command override。非本地/Docker
明确不支持，超时/取消/输出有界；已有引擎占用单引擎 lane 时可拒绝探测。

旧版本生命周期结果不证明当前 manager/engine/runtime 组合已验证。
Linux 合成测试与交叉编译不证明目标 Windows/GPU 通过。

## Run locally

1. Extract into a **new** directory. Do not overwrite an installation or reuse a
   daily SQLite database. Verify `manifest.json` and the separate ZIP checksum.
2. Provision approved local llama.cpp / Strata executables, model files and their
   matching runtime prerequisites separately. Read
   [engine configuration and exact limits](docs/modeldock-engines.md),
   [configuration](docs/configuration.md), [authentication](docs/authentication.md)
   and [controlled admission](docs/controlled-admission.md).
3. Windows: follow LOCAL-AGENT.zh-CN.md, create private config/modeldock.yaml and
   default state/ INSIDE this selected root. Use Start-ModelDock.cmd; never run
   the exe directly with default config discovery. The following Linux command
   is a separate development-host example, not the Windows launch path:

   Linux:
   ```sh
   LLAMACTL_CONFIG_PATH=/absolute/private/config.yaml ./modeldock
   ```

   Windows PowerShell (selected extraction root):
   ```powershell
   .\Start-ModelDock.ps1
   ```
4. Open the configured manager URL, authenticate through its ordinary login,
   and use the Instances page's ModelDock and Owner resources panels. Verify
   stopped state before any controlled start. Health 200 is not exact readiness.

### 创建实例：无 Origin 的 PowerShell 示例

以下在已获准的新测试库、`created` 名称和端口未占用时使用；
改为实际 URL/已有管理密钥及模型路径。创建只登记配置，不启动或加载模型。
未配置可选 N1/profile 层时保留旧单 Router 保护；已配置时允许多个受控目标，
但仍共享单一引擎进程树准入。不得用换 Origin 绕过 maintenance_required。

```powershell
$body = @{
  controlled = $true
  environment_policy = 'isolated'
  backend_type = 'llama_cpp'
  backend_options = @{ port = 8102; no_models_autoload = $true; models_max = 1 }
  control = @{
    engine = 'llama_cpp'
    models = @{ alpha = @{ path = 'D:\Models\synthetic.gguf' } }
  }
} | ConvertTo-Json -Depth 8 -Compress
# $managementKey 是私下取得的已有管理密钥，不要写入公开日志。
$headers = @{ Authorization = "Bearer $managementKey" }
Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:8080/api/v1/instances/created' `
  -Headers $headers -ContentType 'application/json; charset=utf-8' `
  -Body ([System.Text.Encoding]::UTF8.GetBytes($body))
Invoke-RestMethod -Method Get -Uri 'http://127.0.0.1:8080/api/v1/instances/created' -Headers $headers
```

不设置 Origin。用 `ConvertTo-Json` 编码，避免手写 Windows 路径反斜杠；原始
JSON 应写 `"path":"D:\\Models\\synthetic.gguf"`，或使用 `D:/Models/synthetic.gguf`。
`control.engine` 是引擎字段，`control.models` 的每个值必须为模型对象；
不要写 `"models":{"engine":"llama_cpp",...}`，其中字符串会导致 Decode 400。
无效 JSON、错误字段类型返回 `invalid_request / Invalid request body`，不是
Origin/CSRF 证据。诊断时核对实际请求字节与字段类型，不取消认证/CORS/校验。

### 首次 recovery_required（不可自动解锁）

1. 先 `GET /api/v1/instances/{name}/control` 取得当前安全快照。
2. **独立核对**本实例状态、归属进程树确已退出、配置端口已释放；不能只相信
   `running=false`，不能接管/停止外部进程，未知就保持屏障。
3. 管理员确认上述事实后才 PUT **同一 control 资源**：
   `{"boot_id":"<本次 control GET 的 boot_id>","expected_revision":0,"verified_stopped":true}`。
   `0` 必须替换为本次 GET 的实际 revision。服务端仍复核进程树、端口和 preset；
   冲突时重新 GET/核对，不盲重放或循环解锁。UI 也会先 fresh GET 再要求确认。
4. 再 GET 确认 stopped。恢复不会自动 resume owner、start 或 load。

**resource-policy 是独立资源身份**：主人暂停/恢复的 PUT 必须先
`GET /api/v1/resource-policy`，使用其自己的 `boot_id`/`revision`，不能借用实例
control 的身份。`environment_policy: isolated` 保留 ambient `LLAMA_*` 过滤；
宿主机意外 `LLAMA_API_KEY` 是引擎环境污染，不应复制为管理器 key。显式受信
backend/instance 环境可覆盖，须私下核对而不是在报告打印密钥。

One manager per node: the shared single-engine lane covers that manager's daily
use, evaluations and finite estimator processes; it is not an OS-wide lock
against unrelated programs or independently launched managers. Owner pause takes
priority. Stop only demonstrably owned process trees. Unknown release/capacity
is not success, and resume never implicitly loads a model.

Tuning saves a **DRAFT**, not a daily configuration. Publication and recipe apply
require separate explicit confirmation. Restore is configuration-only, requires
stopped state and never loads/resumes. llmfit is bounded recommendation-only;
its estimates are not measurements. See [tuning](docs/gguf-agent-tuning.zh-CN.md)
and [client usage](tools/evaluator/README.md). Python 3 is needed only on the
external tuning client's host (and by a separately provisioned Python Strata
installation), not for ordinary manager/UI operation.

## Requirements and evidence limits

- Linux amd64 candidate: standard dynamic libc/loader compatible with its build;
  inspect with `ldd` before use. Windows amd64 candidate: local Windows runtime
  prerequisites and separately approved engine libraries/drivers. Windows daily
  operation uses local state and engines; Linux need not be online.
- No service, startup, firewall, credential-store, driver or installer changes
  are performed. Local first configuration and foreground use follow the user's
  specific current permission; package delivery alone is not target deployment.
- Cross-building proves compilation only, not target Windows runtime, nested Job,
  real Strata, GPU, throughput, long-context or authentic business quality.
  Synthetic tests are explicitly SYNTHETIC/no GPU. Quality comes before speed.
- `provenance/components.json` identifies this manager and upstream contracts.
  Hashes are integrity checks, not signatures or complete runtime attestation.
- [LICENSE](LICENSE), [third-party notices](THIRD_PARTY_NOTICES.md), bundled
  dependency notices under `licenses/`, and [AGENTS.md](AGENTS.md) apply.

For source builds and repeatable synthetic acceptance, use the corresponding
source repository, not this binary package. [Source README](SOURCE-README.md)
and [build notes](packaging/windows/README.md) describe those commands; source
files/toolchains are not bundled in this package.
