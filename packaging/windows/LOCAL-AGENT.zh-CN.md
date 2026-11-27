# 当地 Agent：在当前解压根完成正式运行

用户只需说：**“请在这个解压目录按 LOCAL-AGENT.zh-CN.md 完成 ModelDock 首配并正式运行。”**

当前含 `modeldock.exe` 的解压根就是用户选定的正式部署根；不要再复制到 app、verify、releases 或 current。程序、`config/modeldock.yaml`、默认 `state/` 和日志都留在这里。例如用户选 `D:\LLM\modeldock`，实际程序就是 `D:\LLM\modeldock\modeldock.exe`。例子不是硬编码位置。

## 1. 核身份、输入和边界

- 先读 `README.md`、`AGENTS.md`、`manifest.json` 和 `provenance/components.json`。用独立提供的 ZIP SHA256 核包，再核 manifest 全部成员摘要；摘要是完整性校验，不是签名。此包修订为 **r4-portable2**，程序版本为 **0.1.0-integration-r4-portable2**，程序源码和包源码分别记录。构建与离线检查不等于目标 Windows 实测。
- 只用本机已有 PowerShell；不需要 Go、Node、Python、C 编译器或 CUDA Toolkit。不 SSH/远程 shell 代部署，不安装服务/自启、不改驱动/网络/NTFS、不删除旧安装。只管理本次根和明确提供的外部资源。
- 定向取得用户已提供的可信引擎程序路径、GGUF 文件及所在目录，确认管理端口与引擎端口空闲。不扫全盘，不依赖历史测试目录；外部引擎/GGUF 可直接引用，不强制复制。若关键路径未提供，一次集中询问缺项；不让用户填写 YAML/JSON 技术细节。引擎来源与版本见 README 固定 Release 表，不自动下载或安装 Strata。
- 先确认用户已授权当前根内新私有配置、受控实例和正常前台启动；文档本身不授予执行权限。模型加载/短任务按用户本次具体许可；未覆盖时只启动管理器，不偷偷跑 GPU。旧 DB、旧凭据、旧 owner latch 不复制。

## 2. 一次完成私有配置（仅本地，不输出秘密）

下面各段在同一 PowerShell 会话执行，`$Root` 必须是已经选定的解压根。不要打开 transcript、打印变量/完整配置、回传原始请求头或把秘密写进命令行。先核目标 `config/modeldock.yaml` 不存在；已有配置则读取现状，不覆盖或重新生成密钥。

```powershell
$Root = (Get-Location).Path  # 先把当前目录切到用户选定的解压根
$Config = Join-Path $Root 'config\modeldock.yaml'
if (Test-Path -LiteralPath $Config) { throw '已有配置，禁止覆盖；先核现状。' }
# 环境变量优先于 YAML。不要沿用其他安装的 LLAMACTL_* 覆盖。
$ambient = @(Get-ChildItem Env: | Where-Object Name -Like 'LLAMACTL_*')
if ($ambient.Count -gt 0) { throw '当前进程存在 LLAMACTL_*；在干净本地会话启动，不打印值或修改系统环境。' }
# 用包内完整模板；先在内存中替换，再一次写入无 BOM UTF-8。
$text = [IO.File]::ReadAllText((Join-Path $Root 'config\modeldock.example.yaml'))
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
$bytes = New-Object byte[] 32
$rng.GetBytes($bytes)
$managementKey = [Convert]::ToBase64String($bytes)
$rng.Dispose()
$text = $text.Replace('management_keys: []', ('management_keys: ["' + $managementKey + '"]'))
# 填用户明确提供的路径；不使用下面占位值，不复制引擎或模型。
$EngineExe = '<实际外部 llama-server.exe 绝对路径>'
$ModelFile = '<实际 GGUF 绝对路径>'
$ModelRoot = Split-Path -Parent $ModelFile
if (-not (Test-Path -LiteralPath $EngineExe -PathType Leaf)) { throw '引擎路径不可用' }
if (-not (Test-Path -LiteralPath $ModelFile -PathType Leaf)) { throw '模型路径不可用' }
# 单引号 YAML：路径里的单引号须加倍；反斜杠不需 JSON 转义。
$text = $text.Replace('C:/APPROVED-ENGINE/llama-server.exe', $EngineExe.Replace("'", "''"))
$text = $text.Replace('C:/APPROVED-MODELS', $ModelRoot.Replace("'", "''"))
# 实际 --version 仅为有界身份观察，不加载模型。不把推荐 build 当实际观察。
# 在外部程序来源获准、无引擎占用时当地执行；失败/未知需记录 unknown，不伪造版本。
# 将 ACTUAL-ENGINE-IDENTITY 替换为当地真实观察或 unknown + 私下保留的文件摘要标识。
$engineDigest = (Get-FileHash -LiteralPath $EngineExe -Algorithm SHA256).Hash.ToLowerInvariant()
$text = $text.Replace('ACTUAL-ENGINE-IDENTITY', ('llama_cpp/local-sha256:' + $engineDigest))
# Windows named-profile save/use 要求 administrator_read_only_placement=true。
# 只有本人已确认可信个人机、本地引擎/模型/配置不受不可信写者修改时设 true；
# 这是部署信任声明，不是 NTFS 强制只读证明。缺该事实时暂停 profile save/use，
# 不自动改 ACL，也不因它阻止独立的管理器启动。
# $text = $text.Replace('administrator_read_only_placement: false', 'administrator_read_only_placement: true')
# 可选删除 PIN：本人在本地秘密输入；不要求在聊天提供，不打印/不写入回执。
# 未设置时保持 admin_pin: ""，只禁止删除，不妨碍添加/使用。
# 根据现场需要在内存中填完整 GPU UUID；空数组不是 GPU 0，不猜 ordinal。
if ($text.Contains('APPROVED-') -or $text.Contains('ACTUAL-ENGINE-IDENTITY')) { throw '仍有未替换占位符' }
[IO.File]::WriteAllText($Config, $text, (New-Object Text.UTF8Encoding($false)))
# 阻止配置加载器寻找其他安装的 .env；空文件无密钥。不覆盖已有 .env。
$dotenv = Join-Path $Root 'config\.env'
if (-not (Test-Path -LiteralPath $dotenv)) { [IO.File]::WriteAllText($dotenv, '') }
```

根据已核端口改模板中的管理端口8080/实例端口8102；保持回环。YAML 中 N1 `instance: local` 是主目标名，不会自动创建实例。`roots.approved` 是模型目录白名单；实例通过下一步 API 创建并保存在本根 DB。`data_dir`、DB、实例及日志保持模板相对路径；不用外部 data 目录。引擎实际身份观察与文件摘要分别记录，不能把摘要当源码版本。

如需要 PIN，由本人用本地秘密输入界面写四位 ASCII 字符串（保留前导零）；不要通过 Agent 聊天或工具输出传递。管理密钥在当地配置文件内保存，只在需要认证时在内存读取；后续浏览器用正常登录，不使用默认密钥，也不要触发空 management_keys 的临时密钥打印分支。

## 3. 正常启动和登记受控实例

从正常入口 **`Start-ModelDock.cmd`**（或 `Start-ModelDock.ps1`）前台运行。保持窗口；当地 Agent 需要后台调度时也只能让正常入口在可见本地控制台运行，不替换为包外启动脚本。启动器已固定自身目录和 `config/modeldock.yaml`，不要直接双击 exe 走默认配置发现。

另一个本地 PowerShell 会话：将前一步本地持有的密钥放进 `$managementKey`，不显示；重启后可由当地工具从本根 YAML 私下取得，不执行/输出完整配置。填实际管理端口和 `$ModelFile`。

```powershell
$Base = 'http://127.0.0.1:8080'
$Headers = @{ Authorization = "Bearer $managementKey" }
function Call-ModelDock($Method, $Path, $Body) {
  $a = @{ Method=$Method; Uri=($Base + $Path); Headers=$Headers; ErrorAction='Stop' }
  if ($null -ne $Body) {
    $a.ContentType = 'application/json; charset=utf-8'
    $a.Body = [Text.Encoding]::UTF8.GetBytes(($Body | ConvertTo-Json -Depth 20 -Compress))
  }
  Invoke-RestMethod @a
}
# 只对不存在的 local 创建一次；若已有，GET 读回比对，不重复 POST/覆盖。
$options = @{
  controlled=$true; environment_policy='isolated'; backend_type='llama_cpp'
  backend_options=@{ port=8102; host='127.0.0.1'; no_models_autoload=$true; models_max=1 }
  control=@{ engine='llama_cpp'; models=@{ initial=@{ path=$ModelFile } } }
}
$instance = Call-ModelDock 'POST' '/api/v1/instances/local' $options
$readback = Call-ModelDock 'GET' '/api/v1/instances/local' $null
$control = Call-ModelDock 'GET' '/api/v1/instances/local/control' $null
```

创建不启动模型。若 recovery_required，先独立核本实例归属进程已退出、引擎端口无人监听、没有未知工作，再用本次 control 的 boot_id/revision 正常恢复（README recovery 节）；不得自动无条件 verified_stopped。Owner policy 是另一资源身份，暂停不能擅自解除。

打开 `$Base` 正常网页登录，管理密钥通过本地秘密输入；`GET /api` → `/api/guide` → 按需主题/参数，完整机读合同 `/api/openapi.json`。首次 N1 发现→核验→保存（不加载）可用以下 PowerShell；只核验用户给出的一个文件，不扫全盘：

```powershell
$P = '/api/v1/instances/local'
$inv = Call-ModelDock 'GET' ($P + '/inventory') $null
$scan = Call-ModelDock 'POST' ($P + '/inventory/scans') @{root_id='approved'; filename=(Split-Path -Leaf $ModelFile)}
if ($scan.partial -or $null -ne $scan.next) { throw '扫描不完整；按 API continuation/offset 继续，不选部分结果冒称完整。' }
$choices = @($scan.candidates | Where-Object name -EQ (Split-Path -Leaf $ModelFile))
if ($choices.Count -ne 1) { throw '精确候选不唯一' }
$inv = Call-ModelDock 'GET' ($P + '/inventory') $null
$artifact = Call-ModelDock 'POST' ($P + '/inventory/verify') @{
  boot_id=$inv.boot_id; expected_revision=$inv.revision; idempotency_key=[guid]::NewGuid().ToString()
  scan_id=$scan.scan_id; candidate_id=$choices[0].candidate_id
}
if ($artifact.identity_level -ne 'verified' -or $artifact.file_state -ne 'complete') { throw 'GGUF未核验完成' }
$profile = Call-ModelDock 'POST' ($P + '/load-profiles') @{
  name='日常加载'; engine='llama_cpp'; artifact_id=$artifact.artifact_id
  artifact_manifest_digest=$artifact.manifest_digest; parameters=@{context=4096}
}
$profileReadback = Call-ModelDock 'GET' ($P + '/load-profiles/' + $profile.profile_id) $null
```

`context=4096` 是显式首配示例，不保证本机能加载；GPU 层/批次按用户现有可用配置和资源设置，不自动调优或照抄999。保存成功不等于模型就绪。Strata 不适用此 llama_cpp 首配代码，需按 `docs/modeldock-engines.md` 的独立 pin 合同，不自动安装。

## 4. 首次运行核验，然后保留正式根

按实际发布说明区分离线检查和目标机验证。当地 Agent 在已有许可内完成必要核验，不以旧版本结果冒称当前字节通过：

1. 核实际进程 executable 是当前根的 `modeldock.exe`、配置是本根 YAML，DB/具名文件/日志在 `state/`。从另一个 CWD 调用本根启动器仍使用同根。空格根的独立路径兼容测试仅在实际用户根含空格时顺带验证；否则明确未验，不为补勾把正式安装搬进隐藏测试根。
2. 正常网页登录、`/api`/中文主题/参数可读；已保存 profile 按精确名称/ID读回。仅在用户本次已准许模型短任务时，在 **UI 实际点击 Use**，等 exact ready，用用户自己的一个短请求，再 Release 到 cleanup=released；未获模型许可则准确留未验，不以 API 替按钮、不重做历史 PIN 全负例/Strata/长稳/调优。发现暂停或资源不足保持保护。
3. 已无活动 use、模型已释放后，UI **Exit manager normally**，或管理认证 POST `/api/v1/manager/shutdown` body `{"confirm":true}`；等进程正常退出和监听关闭。然后从不同 CWD 通过**同一个根启动器**重启，正常认证、实例/profile 版本与文件摘要保持，未自动加载。再次需要模型时照正常 recovery 核事实，不复制旧 boot/revision。
4. 不要在正在正式使用时挪走私有配置制造故障。Windows运行结果与Linux同源/启动器静态检查分开。

本地记录仅记：包修订/摘要、exe 摘要/版本、已核根一致、各项真实结果、正常退出/同根重启、明确未验及原因。不含密钥/PIN/私有配置/DB/模型正文。个人部署及现场笔记保存在源码根的 Git-ignored `private/` 或既有私有运维记录中，不进入公开源码、内嵌文档或发布包。保留旧安装；交付压缩包不等于目标机已上线。
