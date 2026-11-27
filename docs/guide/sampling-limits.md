# 新鲜采样、完整性与短程结论边界

本页从 `/api/guide` 单独读取；先执行 [use/ready/推理/release](/api/guide/use-inference-release.md) 即可获得本页查询的真实 run_id。Agent只在客户端解释自然语言目标，服务器只收typed字段；没有“帮我测稳定性能”的 NLP端点。保留原资源准入/owner pause/归属约束，不重建优化或基准平台。

## 观测调用顺序与完整示例

1. 接受具名 profile的use并等待ready；加载阶段请求共享服务的新鲜边界/周期样本。
2. 每条普通调用方推理也记录 inference阶段。结束/release后查询同一run的证据。
3. GET observation/resources只读共享缓存，不为每个 HTTP读者起一个collector，也不保证HTTP请求时刻恰好采样。
4. 查询事件中的load/inference资源观测，先看缺失/过期/时间/覆盖，不能只挑一个最低峰值当“余量成功”。

以下Python3示例仅查询已有run，不生成/加载/释放新工作。设置 `BASE`、`INSTANCE`、`API_KEY_FILE`、`RUN_ID`；key需对应目标实例的service_use和observe capability或管理鉴权。示例打印的是公共观测；实际应用日志仍应遵循数据最小化。

```python
import json, os
from pathlib import Path
from urllib.parse import quote
from urllib.request import Request, urlopen
base = os.environ['BASE'].rstrip('/')
p = '/api/v1/instances/' + quote(os.environ['INSTANCE'], safe='')
headers = {'Authorization': 'Bearer ' + Path(os.environ['API_KEY_FILE']).read_text().strip()}
def get(path):
    with urlopen(Request(base + path, headers=headers), timeout=30) as r: return json.load(r)
use = get(p + '/service-uses/' + quote(os.environ['RUN_ID'], safe=''))
observation = get(p + '/observation')
print(json.dumps({'use': use, 'cached_observation': observation}, ensure_ascii=False, indent=2))
# Examine use.events resource payloads per stage, not a fabricated aggregate score.
```

## 如何读资源证据

同一个共享采样goroutine仍是唯一collector；fresh请求会合并，load/inference边界及运行中约200ms请求不等于每200ms一定有一个有效新样本。资源证据含阶段开始/结束时间、持续时间、read_attempts、distinct_snapshots、missing_snapshots、各metric的observed/missing/stale计数和coverage比例、首末观测/metric时间、最大采样间隔与limitations。具体键/结构见按需 `/api/openapi.json` 的 DeploymentResources（来源 `/api/openapi/control.yaml` 也保留）。

* 缺失/过期/无法匹配GPU设备的内存保持unknown；不能以0填补，不给虚假的余量通过。`margin_conclusion`为 `unknown_not_a_capacity_guarantee`。
* 很短的请求为 `quick_smoke`；更长但不完整为 `longer_observation_incomplete_not_comparable`；较完整且足够长也最多是 `comparison_candidate_not_stability_proof`，不是稳定性结论。
* 边界fresh与周期采样仍可能漏瞬时峰值。GPU是整卡指标，不是本进程独占内存归因；其他进程/缓存/后台活动会干扰对比。重复对比需相同模型/引擎/typed参数、设备映射、请求和足够采样覆盖，并独立说明环境。
* 观察schema的允许上限不是硬件承受能力保证。短跑绝不证明稳定性能、满上下文、业务质量、长时间无OOM或生产安全；一次小prompt不是全context压力测试。
* synthetic引擎/虚拟设备/离线包只证明产品链路与约束，不代表真实Windows/GPU/CUDA验收。

更改采样解释不解除原有容量准入、owner暂停/取消、ready generation或进程树所有权检查。GPU configured/resolved的未知边界见 [Windows/GPU](/api/guide/windows-gpu.md)。
