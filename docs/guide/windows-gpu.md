# Windows 前台入口、正常退出与真实 GPU 选择信息

本页是 `/api/guide` 的一个独立主题，不替代 [鉴权](/api/guide/authentication.md)、[引擎安装/pin](/api/guide/engines.md) 或进程所有权保护。自然语言指令仅由调用 Agent 理解；服务器收 typed 请求，没有 NLP/任意进程控制端点。

## 固定安装/配置/正常重启顺序

1. 每版本独立目录，保留旧版本与状态；外部引擎/GGUF不在轻量包内，不在目标安装 Go/Node/Python/CUDA Toolkit。不同安装用各自端口与独立状态目录；不能两个管理器同时写同一目录。
2. 把 `config/modeldock.example.yaml` 复制为同目录 `config/modeldock.yaml`，管理员配置自己的管理密钥、端口、状态目录、外部引擎路径、受控实例和白名单。示例密钥/PIN为空；Strata须独立安装固定摘要的原生模型配置和可执行文件。
3. 双击 `Start-ModelDock.cmd`，或从该目录运行 `./Start-ModelDock.cmd`。相邻 PowerShell脚本前台启动相邻 modeldock.exe，工作目录固定该安装，选定配置只为 `config/modeldock.yaml`；缺失直接失败，不回退日常配置。仅设置子进程环境，无服务/自启动/守护/自动重启循环。
4. 修改配置前正常退出：UI的 **Exit manager normally** 确认，或前台 Ctrl+C，或下述管理鉴权 HTTP shutdown。等待管理器和其持有树正常退出、端口关闭；未知/非本管理器进程不能擅自终止。再编辑该配置、重开同一个入口。
5. 删除 PIN是例外：每次 DELETE重读选定文件，改变/清空下一次生效，不需为 PIN单独重启。

完整 typed 管理调用示例（Python3仅为另一个可选客户端，Windows入口不需要它）：设置 `BASE`、`API_KEY_FILE`。代码先查询 allowlist 公共信息，再等待操作者确认，实际请求正常退出。

```python
import json, os
from pathlib import Path
from urllib.request import Request, urlopen
base = os.environ['BASE'].rstrip('/')
headers = {'Authorization': 'Bearer ' + Path(os.environ['API_KEY_FILE']).read_text().strip(),
           'Content-Type': 'application/json'}
with urlopen(Request(base + '/api/v1/manager', headers=headers), timeout=30) as r:
    info = json.load(r)
print(json.dumps(info, ensure_ascii=False, indent=2))  # only public GPU/lifecycle allowlist
assert input('Type EXIT to stop this manager normally: ') == 'EXIT'
req = Request(base + '/api/v1/manager/shutdown', method='POST',
              data=b'{"confirm":true}', headers=headers)
with urlopen(req, timeout=30) as r: assert r.status == 202
# 202 means shutdown requested, not evidence of process/port exit.
# Wait for the foreground launcher to return and verify the port closed before restarting.
```

## GPU 配置与解析，不猜 GPU0

在选定软件 YAML中：

```yaml
gpu:
  device_uuids: []  # 空=软件不覆盖，绝不是默认选择物理GPU0
```

显式选择用公共、完整 `GPU-xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx` UUID数组，最多16且不重复。管理员从本地公共设备清单确认 UUID，不把 nvidia-smi物理 index当 CUDA ordinal；需要多卡时数组顺序就是可见顺序。软件选择最终作用于实际引擎子进程：`CUDA_DEVICE_ORDER=PCI_BUS_ID`、UUID列表的 `CUDA_VISIBLE_DEVICES`，覆盖冲突的实例/后端设置；采样也映射到相同 UUID物理设备。

GET `/api/v1/manager`（管理鉴权）分别显示 configured UUIDs 与 resolved 公共 index/UUID/name/PCI bus ID/资源指标。这不是全配置/env输出，也不是进程正在使用这些设备的 attestation。默认/设备不存在/缓存过期/无权限/不能解析均为unknown，不悄悄选另一张卡。空软件选择保留原实例/后端规则；不明运行时默认继续unknown。不要导出整个环境、配置、argv、请求头或密钥作为诊断。

实际 Windows启动、驱动/CUDA、VRAM、性能/满上下文/质量必须在经授权的目标环境独立验证；Linux synthetic与跨编译不证明这些结果。短采样也不能补足这类证明，见 [采样边界](/api/guide/sampling-limits.md)。
