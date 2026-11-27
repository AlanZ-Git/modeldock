# ModelDock r4：具名加载配置与本地运行

本页是 r4 的操作补充，不替代既有鉴权、受控实例、路径白名单和进程所有权约束。旧 recipe/调优/评测记录与证据等级保持原样；不会自动转换旧 recipe。

运行中先 `GET /api` 获取文档/协议版本、鉴权摘要、软件支持的精确引擎 ID（`llama_cpp`、`strata`）和直接链接；软件支持不代表本部署已安装/运行可用，后者需认证读实际目标能力，无法确认保持unknown。`/api/engines/{engine}/parameters` 按引擎返回当前验证能力生成的含义/单位/默认、省略/null/0语义、原生INI/Strata映射与限制。`GET /api/guide` 返回中文标题、用途、适用引擎、稳定URL与推荐入门页，再按需读六个完整主题。完整当前机器合同为 `/api/openapi.json`，复用 control YAML 与旧 Swagger 转换合并；原 `/api/openapi/control.yaml`、`/api/openapi/legacy.json` 与既有Swagger保留。离线主题在 [docs/guide/discovery-save.md](guide/discovery-save.md)。自然语言目标仅由调用方Agent解释成typed字段；服务器不解析自然语言、不增加NLP端点。

## Windows：固定入口、固定配置、正常退出

1. 用户选定的**解压根就是正式运行根**，不再复制到 app/verify/版本子根；保留旧安装与历史状态。引擎、GGUF 可原位引用；轻量包不携带它们，也不安装 Go/Node/Python/CUDA Toolkit。
2. 当地 Agent 依据用户本次正式运行许可按包内 LOCAL-AGENT.zh-CN.md 在根内生成 `config/modeldock.yaml`，完成私有管理密钥、端口、外部引擎绝对路径、受控实例与 N1 白名单；默认数据/日志在 `state/`。示例没有可用密钥，也没有默认删除 PIN。无需用户手工编写技术配置。Strata 仍须独立原生配置/可执行文件 pin。
3. 双击 `Start-ModelDock.cmd`。PowerShell 启动器仅前台运行其旁边的 `modeldock.exe`；工作目录固定为该版本目录，配置固定为 `config/modeldock.yaml`。缺少选定配置直接拒绝，不回退到用户日常配置。它只设置子进程环境，不修改系统/用户环境、服务或自启动。
4. 修改配置后，在已鉴权 UI 的 **Exit manager normally** 中确认退出，或在前台控制台按 Ctrl+C。等待正常退出（包括本管理器持有的引擎树释放），然后重新启动。不要在工作中直接关闭窗口。正常退出不会寻找或终止不属于本管理器的进程。
5. 相邻安装可用不同端口与各自独立状态目录共存；不要让两个管理器同时写同一状态目录。路径可以使用带引号的 Windows 绝对路径；引擎 DLL 依其本身的部署要求位于外部引擎目录。

`GET /api/v1/manager` 返回显式允许的 GPU 公共信息与退出能力；`POST /api/v1/manager/shutdown` 的 JSON 为 `{"confirm":true}`，必须有管理鉴权。它只通知既有优雅退出路径，不是任意进程控制 API。配置文件/数据库写入中已开始的配置提交会用有界上下文完成同一版本保存；取消之后不会继续启动/加载。

## GPU 选择：配置与实际可解析信息分开

管理员在选定软件 YAML 中设置：

```yaml
gpu:
  device_uuids: []  # 空：软件不覆盖；不是“选择 GPU 0”
```

需要明确选择时，将公共设备完整 `GPU-xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx` UUID 放入数组（最多 16 个，不能重复）。不要把 nvidia-smi 的物理 index 当成 CUDA ordinal。软件选择优先于实例/后端的 CUDA 环境，实际子进程设置 `CUDA_DEVICE_ORDER=PCI_BUS_ID` 和 UUID 顺序的 `CUDA_VISIBLE_DEVICES`；短程采样也解析到同一批物理设备。

UI 的 **Query public GPU selection / manager exit** 只显示配置 UUID、已解析的 index/UUID/name/PCI bus ID 与资源指标。解析依赖共享采样缓存；设备消失、采样过期、无权限或未知时保持 unknown，容量保护不会猜另一个设备。未设置软件选择时，现有后端/实例显式环境仍按原约定生效；无法证明的运行时默认选择保持 unknown。这里的解析不是运行中进程设备归属证明。不会展示完整配置、argv、环境、请求头或密钥。

## 具名 LOAD 配置：保存的是加载设置，不是测试请求

打开 ModelDock 页，选择受控实例；若重启后提示 recovery，先独立确认原有进程树和端口已释放，再执行既有恢复确认，不能绕过该保护。

1. 在 **Named load profiles** 从管理员白名单根发现文件，核验 GGUF（分页/部分扫描只代表已发现部分）。也可选择已经核验的 artifact。
2. 输入唯一名称，**明确选择 llama.cpp 或 Strata**，填写该引擎支持的 typed load JSON。
   - Strata 仅 `context / pool_workers / kv_resident / prefill / kv_grow`。`kv_resident` 仅 32768、49152、65536。
   - llama.cpp 使用原受控字段，如 `context / gpu_layers / batch / ubatch / threads`；实际字段/范围以 control 的 parameters 为准。
   - 跨引擎字段（包括 null）、未知键、非法组合拒绝，不静默忽略。切换 UI 引擎会清除上一引擎的参数。
3. 保存后，可按精确 ID 或唯一名称读取，更新为新版本，或将历史版本恢复为一个**新保存版本**；恢复本身不启动引擎。名称在**同一管理器服务的所有实例和引擎间全局唯一**，精确、区分大小写，保存时去掉首尾空白；不要求 `l_`/`s_` 前缀。CREATE和修改加载参数的PUT必须显式带engine；PUT必须与已存引擎完全一致，不能转换，需要另一引擎时另存新配置。纯改名PUT `{name,expected_version}` 不需engine，保留加载字段并新增版本；提交任何实际加载字段（包括null/空）仍需显式engine。使用/查询/删除/改名可省略engine；冗余匹配接受，错误拒绝。服务级 `/api/v1/load-profiles?name=...`、`/{id}`、`/use` 定位实际归属实例后检查其既有权限，没有目标授权仍拒绝，原scoped路由保留。手工跨实例重名使所有按名称查询/use/delete409，精确ID仍确定。
4. **Use** 获取有期限的 accepted use；用精确 use ID 查询进度/断线重连，直到 ready。它沿用原有管理鉴权、实例 capability、owner pause、容量保护、取消与所有权释放。保存/使用不要求 PIN、发布或业务质量证据。
5. 每次请求自行提供 `messages` 与允许的生成参数；UI 的 Caller prompt / Per-request generation 不保存进加载配置。没有隐含测试 prompt、max_tokens=128 或测试模板协议。省略 max_tokens 就保持省略，由外部引擎处理其本身默认值。当前允许 `max_tokens / temperature / top_p / top_k / min_p / seed / chat_template_kwargs.enable_thinking`，以及 model/messages/stream；本地 UI 的单次示例不代表通用业务质量。
6. 完成后 **Release accepted use** 并查询到 cleanup=released。空闲与绝对期限、owner pause 仍会结束该 use。不要在超时/断线后盲目重放接受请求；优先用已返回 use ID 查询。

## 文件权威与一次请求删除

每个配置只有 `data_dir/load-profiles/<精确32位小写十六进制ID>.json` 一个权威文件；同一文件保存版本历史。SQLite 保留旧调优/评测/执行历史，不作为配置恢复来源，没有自动迁移或索引复活。

管理员在软件 YAML **另行设置自己的**四位 ASCII 数字字符串：

```yaml
load_profiles:
  admin_pin: ""  # 未配置即禁止删除；请自行设置并保留引号，包括前导零
```

PIN 不是 API token，也不能取代鉴权。没有通用默认值。此键每次删除从选定软件文件重新读取：修改或清空后，下次 DELETE 立即采用新值；未加引号的 YAML 数字、缺失/损坏/不可读文件全部拒绝。不要把真实 PIN 交给 Agent、写进 URL、截图、日志或工单。

UI 点 Delete 只打开本地输入框，收集四位 PIN 后才发出**唯一一条** `DELETE /api/v1/instances/{name}/load-profiles/{exact_id}`，JSON 为 `{"admin_pin":"<管理员本地输入>"}`。不先发空 PIN 探测，不使用 challenge/token/预授权/待删除阶段。缺失、类型/格式错误、错误 PIN、未配置 PIN 都拒绝且不删除；成功之后精确 GET/use 为 404，列表不再出现。

有本地文件权限的持有人也可直接删除**那个 ID 的一个 JSON 文件**，不需要清空数据库。下一次 list/read/new use 及重启都不复活它。API create/update/delete/use 在同一服务锁下排序，名称冲突检查跨所有实例与引擎；接受时冻结加载快照。文件被删后已接受的使用（包括在途推理）继续按快照运行并正常释放；新使用失败。更新直接写已存在文件的 inode，不以 rename 重建，因此并发手工 unlink 不会被迟到写者恢复。代价是突然断电/部分手工编辑可留下无效 JSON，读取失败关闭；必要时由管理员单独备份该文件，不做自动恢复。

删除只移除该配置文件：**不删除 GGUF、引擎、证据、测量历史，也不隐式停止正在使用的推理**。本地替换/编辑与 API 同时发生并不是跨进程事务；已读取并接受的操作使用其冻结快照，文件删除后发起的新操作必须重新读取且失败。不要同时运行两个写同一目录的管理器。

## API 速查（沿用已有鉴权与 capability）

基址 `P=/api/v1/instances/{name}`：

| 方法 / 路径 | 用途 / JSON |
|---|---|
| GET `P/load-profiles` | 当前有效文件列表 |
| GET `P/load-profiles?name=<编码后的精确名称>` | 唯一名称精确读取 |
| GET `P/load-profiles/{id}` | 精确 ID 读取 |
| POST `P/load-profiles` | `{name,engine,artifact_id,artifact_manifest_digest,parameters}` |
| PUT `P/load-profiles/{id}` | 完整加载字段含engine加 `expected_version`；或纯 `{name,expected_version}` 改名，均新增版本 |
| POST `P/load-profiles/{id}/restore` | `{expected_version,restore_version}` |
| POST `P/load-profiles/{id}/use` | 既有 `{boot_id,expected_revision,idempotency_key}` 加可选 `version,idle_seconds` |
| POST `P/load-profiles/use` | 同上，加且仅加 `profile_id` 或 `profile_name` 一个选择器 |
| DELETE `P/load-profiles/{id}` | 单次 `{admin_pin:四位ASCII数字字符串}` |
| DELETE `P/load-profiles?name=<编码后的精确名称>` | 同样单次PIN请求，在目标实例内同锁解析精确ID后删除；UI仍使用精确ID |
| GET `P/service-uses/{run_id}` | 进度、ready/use identity、短程采样与释放证据 |
| POST `P/service-uses/{run_id}/release` | 既有安全 envelope；返回 200，仍须查询最终 cleanup |

服务级全局入口（无需猜实例/引擎）：GET/DELETE `/api/v1/load-profiles?name=<精确名称>` 或 `/api/v1/load-profiles/{id}`，POST `/api/v1/load-profiles/use`（同一真实目标envelope加唯一选择器），也可 POST `/api/v1/load-profiles/{id}/use`（不带body选择器）。它们先解析实际归属再检查该目标既有discover/recipe_write/service_use权限；无目标授权403，管理鉴权可用。DELETE在同一JSON带PIN。GET的可选engine放query，use/delete/rename的可选engine放JSON，只允许与已存绑定完全匹配。先用返回instance读实际control身份，再use；不要从另一实例借boot/revision。手工全局重名使所有按名称入口409，ID仍确定。

普通推理仍走 `P/proxy/v1/chat/completions`：携带原鉴权、`X-Service-Use` 与当前 `X-Ready-Token`，model 使用该 use 返回的精确 model。不需要旧 recipe 的测试模板/digest 头。新增层复用 discover、recipe_write、service_use 权限，不给旧 recipe 绕过发布/证据限制。

## 短程内存采样的诚实边界

load 与 inference 使用同一个共享采样服务，在边界要求新样本，并在运行中约每 200ms 请求合并采样；不是每个 HTTP 读者启动 collector。资源事件记录开始/结束、尝试数、distinct snapshots、缺失/过期数、首末时间、最大间隔和有效样本比例。设备数据是整卡观测，不是本进程独占归因；边界采样仍可能漏掉瞬时峰值。

短请求标为 `quick_smoke`。更长但不完整的观测不自动升级为可比较数据；较完整样本也只是 `comparison_candidate_not_stability_proof`。缺失内存就是 unknown，`margin_conclusion` 不声称容量余量成功。短程结果**不是稳定性能、满上下文、质量或生产安全证明**。r3 既有容量准入/owner 安全不被这些采样替代。

Linux synthetic 进程、虚拟 GPU 数据与独立 SQLite/状态测试只证明相应产品链路。Windows 跨编译/离线包检查不代表 Windows 运行验证，更不代表真实 GPU 验证；具体发布的验证范围以发布说明为准。
