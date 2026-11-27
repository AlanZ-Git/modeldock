# 精确查询、全局名称、版本更新与恢复

`GET /api/guide` 是主题目录；本页可单独使用。自然语言意图仅由客户端 Agent 转成 typed JSON，服务器不解释名称或自然语言目标。名称在**同一管理器服务的所有实例/引擎**中全局保留。服务级 GET `/api/v1/load-profiles?name=<精确名称>` 或 `/api/v1/load-profiles/{id}` 先定位实际归属实例，再检查该实例既有 discover capability；无目标授权403，管理鉴权可用，不猜实例/引擎。没有全局匿名列表。原 scoped 查询/列表保留，不扩大其目标范围。手工编辑造成任何跨实例同名时，所有按名称查询/use/delete（包括 scoped）均409，绝不选第一个或本实例那条；精确ID保持确定。名称精确匹配、区分大小写，无引擎前缀要求；保存时去掉首尾空白。

## 顺序与完整示例

1. 用 collection GET 列出本实例有效配置，或 `?name=<URL编码的精确名称>` 得到单个对象。
2. 精确 ID GET 返回所有已存版本；不必带 engine，不能按名称猜 ID。
3. 纯改名 PUT 只提交 `{name,expected_version}`，保留所有加载字段并新增版本，无需 engine。提交任何实际加载字段时需完整加载设置及显式**已保存的同一 engine**；即使字段为 null/空也不能绕过。错误版本409，错误 engine409，不转换。查询的 `?engine=...`、use/delete/rename JSON 的 engine 都是可选匹配断言，不是选择/过滤器；其他未知字段仍拒绝。
4. restore 提交 expected_version 和 restore_version，复制历史加载设置为一个新版本，不启动/加载、不回退版本号。最多128版本；文件最多1MiB。
5. 失联或冲突先精确 GET，确认是否已经成功，不能盲目重放写入。

以下 Python3 示例要求 `BASE`、`API_KEY_FILE`、`PROFILE_NAME`；先已有该配置（可按 [发现/保存](/api/guide/discovery-save.md) 创建），不猜 INSTANCE。它先全局名称查询并取得实际实例，再纯改名、把 context 更新为8192、恢复旧加载设置为新版本。选择受控测试配置运行，不是干跑。

```python
import json, os
from pathlib import Path
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen
base = os.environ['BASE'].rstrip('/')
key = Path(os.environ['API_KEY_FILE']).read_text().strip()
def call(method, path, body=None):
    req = Request(base + path, method=method,
        data=None if body is None else json.dumps(body).encode(),
        headers={'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'})
    with urlopen(req, timeout=120) as r: return json.load(r)
profile = call('GET', '/api/v1/load-profiles?' + urlencode({'name': os.environ['PROFILE_NAME']}))
p = '/api/v1/instances/' + quote(profile['instance'], safe='')
path = p + '/load-profiles/' + profile['profile_id']
profile = call('GET', '/api/v1/load-profiles/' + profile['profile_id'])  # exact ID
old_version = profile['version']
v = profile['versions'][-1]
renamed = call('PUT', path, dict(name=profile['name'] + ' renamed', expected_version=old_version))
assert renamed['versions'][-1]['parameters'] == v['parameters']
settings = {k: v[k] for k in ('engine', 'artifact_id', 'artifact_manifest_digest', 'parameters')}
settings['parameters'] = dict(settings['parameters'], context=8192)
updated = call('PUT', path, dict(settings, name=renamed['name'], expected_version=renamed['version']))
assert updated['version'] == old_version + 2
restored = call('POST', path + '/restore',
                dict(expected_version=updated['version'], restore_version=old_version))
assert restored['version'] == old_version + 3
assert restored['versions'][-1]['engine'] == v['engine']
print(restored['profile_id'], restored['version'])
```

加载参数的 meaning/unit/default/omission/null/explicit0、native_mapping 与实际验证范围按需读 `/api/engines/llama_cpp/parameters` 或 `/api/engines/strata/parameters`。更改 profile 的加载参数不改变已接受 use 的冻结快照；下一次新 use 才取当前版本。恢复也不继承旧 recipe 的发布/业务证据。

每个配置的权威是 `data_dir/load-profiles/<32位小写十六进制ID>.json`，版本历史就在同一个文件。API create/update/delete/use 在同一个管理器锁下排序，名称冲突同时覆盖创建和更新。无 SQLite/cache/index 回退；本地单文件删除后 list/read/new use 及重启都不会复活。损坏文件列表跳过、精确读取失败关闭，不自动恢复。参见 [删除与本地文件](/api/guide/delete-local-files.md)。
