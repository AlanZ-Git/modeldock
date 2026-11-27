# Use → ready → 调用方推理 → release

入口目录 `/api/guide`；本页给完整 typed 调用序列。调用方 Agent 负责把自然语言目标变成明确字段；服务器不做 NLP。配置必须已在目标本地受控实例内保存；用精确 ID 或全局唯一名称选择，不必重填 engine。若冗余填写 engine，只有与已存引擎完全相同时接受，否则409，绝不重解释/转换。服务级 `/api/v1/load-profiles/use` 自动定位实际归属实例，再检查该实例的既有 service_use capability；未获目标授权的 key 仍403，管理鉴权可用。手工编辑造成跨实例同名时，所有按名称 use（包括 scoped 路由）均409，不选第一个或本实例的那条。旧 recipe 的 service-use 及其发布/证据等级仍走旧路径，不因 load profile 绕过。

## 接受不等于 ready

* 不知道实例时先 GET `/api/v1/load-profiles?name=<精确名称>` 或 `/{id}`，从返回的 instance 确定实际目标（需要该目标 discover）。N1 direct key 随后 GET `/api/v1/instances/{实际instance}/inventory` 取该实例真实 boot_id/revision；管理/scoped-controller 可 GET 同一实例 `/control`，但不能假设 N1 key 具有旧control权限。用真实身份和新 idempotency_key，不能借用另一个实例或 resource-policy 的 envelope。管理员须预先独立核验恢复状态；recovery_required/owner pause 的服务拒绝不由客户端自动解除。
* POST `/load-profiles/{exact_id}/use`（不带选择器），或 POST `/load-profiles/use`（只带 profile_id/profile_name 之一）。可带 version，必须等于当前版本；idle_seconds 省略/0→60，范围1..300秒；绝对租期由服务配置限制，最多1800秒。
* 保存返回的 run_id，GET `/service-uses/{run_id}` 至 ready_token 非空；失败/结束的 frozen_at 不得当 ready。断线查询同一 run，不猜新 run；响应丢失可用 `/service-uses?accepted_boot=<boot_id>&key=<idempotency_key>` 查询已接受记录。不要盲目重新接受。
* 每次推理携带同一鉴权、X-Service-Use、当前 X-Ready-Token、返回的精确 model。作用域 capability、归属、ready generation、owner pause、容量保护不变。同一管理器仍只有一个活动 N1/use，不是多模型并行调度器。
* 最后 release（200只是接到释放），GET直到 frozen_at 非空且 cleanup_state=released。超时/owner变更不授予杀未知进程权限。

## 可运行客户端示例

设置 `BASE`、`API_KEY_FILE`、`PROFILE_NAME`；全局查询实际归属，不猜 INSTANCE。选择准备运行的配置，使用已获实际目标 discover/service_use/inference 授权的 key 或管理鉴权。本例真的发一条调用方消息，再正常释放。Python3只是示例客户端，不是 Windows 管理器运行依赖。客户端本地超时后继续按 run_id 查释放证据，不自动重复模型请求。

```python
import json, os, time, uuid
from pathlib import Path
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen
base = os.environ['BASE'].rstrip('/')
key = Path(os.environ['API_KEY_FILE']).read_text().strip()
def call(method, path, body=None, headers=None):
    h = {'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'}
    h.update(headers or {})
    req = Request(base + path, method=method,
                  data=None if body is None else json.dumps(body).encode(), headers=h)
    with urlopen(req, timeout=120) as r: return json.load(r)
profile = call('GET', '/api/v1/load-profiles?' + urlencode({'name': os.environ['PROFILE_NAME']}))
p = '/api/v1/instances/' + quote(profile['instance'], safe='')
def envelope():
    c = call('GET', p + '/inventory')  # actual target identity; no old controller permission required
    return dict(boot_id=c['boot_id'], expected_revision=c['revision'],
                idempotency_key=str(uuid.uuid4()))
accepted = call('POST', '/api/v1/load-profiles/use',
                dict(envelope(), profile_name=os.environ['PROFILE_NAME'], idle_seconds=60))
run_id = accepted['run_id']
print('Accepted; retain run_id:', run_id)
path = p + '/service-uses/' + run_id
try:
    until = time.monotonic() + 120
    while True:
        use = call('GET', path)
        assert not use.get('frozen_at'), ('use ended before ready', use['state'])
        if use.get('ready_token'): break
        assert time.monotonic() < until, 'readiness timeout; query run, do not replay acceptance'
        time.sleep(.2)
    # Existing instance-scoped inference route; both controlled engines retain this URL.
    response = call('POST', '/llama-cpp/' + quote(profile['instance'], safe='') + '/v1/chat/completions',
        {'model': use['model'], 'messages': [{'role': 'user', 'content': 'Reply with hello.'}],
         'max_tokens': 37, 'temperature': 0.2},
        {'X-Service-Use': use['use_id'], 'X-Ready-Token': use['ready_token']})
    print(response)  # application output; do not log private prompts/results in a real client
finally:
    # Release needs this actual target's fresh boot/revision, including after load failure.
    c = call('GET', p + '/inventory')
    call('POST', path + '/release', dict(boot_id=c['boot_id'], expected_revision=c['revision'],
                                      idempotency_key=str(uuid.uuid4())))
    until = time.monotonic() + 30
    while True:
        final = call('GET', path)
        if final.get('frozen_at'):
            assert final['cleanup_state'] == 'released', final['cleanup_state']
            break
        assert time.monotonic() < until, 'release pending; query exact run later'
        time.sleep(.2)
```

具名 profile 的普通请求不要求旧 recipe 测试模板、prompt digest 或 max_tokens=128。允许字段见 [参数发现](/api/guide/discovery-save.md) 与 OpenAPI；加载参数不混入推理请求。当前 per-request 生成包括 max_tokens/temperature/top_p/top_k/min_p/seed/chat_template_kwargs.enable_thinking，另有 model/messages/stream；省略 max_tokens 会原样省略，不由服务插入测试上限。

对于仅有实例级推理权限的调用者，使用既有 `/llama-cpp/{instance}/v1/chat/completions` 或 `/v1/chat/completions` scoped 路由并保持相同 use/token/model；`/api/v1/instances/{instance}/proxy/...` 本身需要管理鉴权。不要扩大 key 权限以绕过路由保护。保存/查询/使用/释放不要求删除 PIN。

删除/更新配置不会修改已经接受的冻结快照或停止在途推理；新 use 重新读文件，删除后404。资源观测不是质量/满上下文/性能证明，见 [采样边界](/api/guide/sampling-limits.md)。
