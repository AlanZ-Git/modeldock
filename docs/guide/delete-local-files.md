# 一次请求 PIN 删除与本地单文件管理

本页可从 `/api/guide` 按需获取。删除只移除一个加载配置文件，不删除 GGUF、引擎、SQLite/测量/评测历史或证据，**不隐式停止已接受 use/在途推理**。它们使用冻结快照并正常 release；删除后的新 use 必须失败404。鉴权和目标实例 recipe_write capability 始终需要，PIN不是 API token，也不授予跨实例权限。

## 管理员独立配置，无默认 PIN

在启动器选择的本地软件 YAML 中单独设置自己的四位 ASCII 数字**字符串**，保留引号和前导零：

```yaml
load_profiles:
  admin_pin: ""  # 空表示禁止 API 删除；自行在本地设置，不是通用默认值
```

每次 DELETE 只从这个选定文件重新读取 PIN。更改/清空后下次立即生效；不必为 PIN 修改重启。文件缺失/损坏/不可读、未加引号的数字、重复 PIN、缺失/格式错误/错误 PIN 都拒绝，不删除。PIN不出现在 URL、列表、响应、错误或服务日志；不要给 Agent/工单/截图真实 PIN。

UI 先在本地收集四位 PIN，再发送唯一一条 DELETE；打开/取消/错误格式不发探测请求。协议没有 challenge、token、预授权、pending-delete 或“先删除再问”。自然语言意图只由客户端理解，服务器只校验 typed 字段。

## 完整客户端示例（实际删除所选配置）

无需删除预检或 challenge；若调用方另行 GET 确认对象，也不是删除预授权。以下代码仅发出**一条 DELETE**，直接使用 `PROFILE_ID` 或 `PROFILE_NAME` 二选一。服务级 `DELETE /api/v1/load-profiles/{id}` 或 `DELETE /api/v1/load-profiles?name=<编码后的精确名称>` 定位实际归属实例后检查其 recipe_write 权限；没有目标授权仍拒绝。原 scoped 路由保留。名称在同一锁内全局解析；手工重复名称（包括跨实例）使全局/scoped 名称删除都409，ID仍确定。无需 engine；JSON 中可冗余填写完全匹配的 engine，错误409，不转换。所有入口的 PIN 必须在这同一 DELETE JSON 中，永不在 URL；UI仍使用精确 ID 路径。

设置 `BASE`、`API_KEY_FILE`，及仅一个 `PROFILE_ID`/`PROFILE_NAME`；服务级路由无需提供或猜 INSTANCE。PIN在终端本地无回显输入，不在命令参数/URL/环境变量中。不要开 HTTP body 调试日志。

```python
import getpass, json, os, re
from pathlib import Path
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen
base = os.environ['BASE'].rstrip('/')
p = '/api/v1'  # service-level resolution, actual owning-target permission required
id_, name = os.environ.get('PROFILE_ID'), os.environ.get('PROFILE_NAME')
assert bool(id_) != bool(name), 'select exactly one ID or exact name'
if id_:
    assert re.fullmatch('[0-9a-f]{32}', id_)
    target = p + '/load-profiles/' + id_
else:
    target = p + '/load-profiles?' + urlencode({'name': name})
pin = getpass.getpass('Administrator deletion PIN (local only): ')
assert re.fullmatch('[0-9]{4}', pin), 'four ASCII digits required; no request sent'
req = Request(base + target, method='DELETE',
    data=json.dumps({'admin_pin': pin}).encode(),
    headers={'Authorization': 'Bearer ' + Path(os.environ['API_KEY_FILE']).read_text().strip(),
             'Content-Type': 'application/json'})
del pin
with urlopen(req, timeout=120) as r:
    result = json.load(r)
assert result['deleted'] is True
print('Deleted configuration:', result['profile_id'])
```

成功后精确 ID/name GET、新 use 应为404，列表中不再出现；缺/坏/错/未配置 PIN为403，不能当成功。网络结果未知先 GET 确认，不重复猜 PIN。邻居配置、模型与历史不变。

## 本地文件权威与并发边界

有本地文件权限的管理员可在 `data_dir/load-profiles/` 删除**一个精确 `<32位小写十六进制ID>.json`**，无需删整个 DB。一个文件内包含该配置的版本历史；没有 cache/index/recipe/SQLite 自动复活路径，下一次 list/read/new use 和重启都从实际文件判断。全局名称也由这一个目录中有效配置文件保留；删除该文件后名称可用于新配置。

示例仅用于已确认的、自己创建的本地测试配置（实际单文件删除，无递归删除）：

```python
import os, re
from pathlib import Path
id_ = os.environ['PROFILE_ID']
assert re.fullmatch('[0-9a-f]{32}', id_)
target = Path(os.environ['DATA_DIR']) / 'load-profiles' / (id_ + '.json')
assert target.is_file() and not target.is_symlink()
# 操作前读取并核对这一个对象，别对整个目录或数据库操作。
import json
p = json.loads(target.read_text())
assert p['profile_id'] == id_
assert input('Type this exact profile ID to unlink: ') == id_
target.unlink()
```

API update/delete/use 在同一服务锁下排序；全局唯一性跨所有实例/引擎的创建/更新。更新只写已打开的既有 inode，不 rename/recreate，手工 unlink 不被迟到更新复活。已读取并接受的 use冻结快照；之后发起的新操作重新读文件。并发手工编辑并非跨进程事务；崩溃/部分编辑可留下无效 JSON并失败关闭，不自动恢复。必要时管理员单独备份这个文件；**一状态目录只能一个管理器**。普通软件配置修改的正常重启见 [Windows/GPU](/api/guide/windows-gpu.md)。
