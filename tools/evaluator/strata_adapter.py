"""Thin bounded pure-rule adapter. No subprocesses, paths, argv or AI transport."""
try:
    from .strata_rules.tune_knobs import Context, plan_arms
except ImportError:
    from strata_rules.tune_knobs import Context, plan_arms

COMMIT = '64524fb9fc82222ddce554c0643b64f056ec8366'
IDENTITY = 'strata/v0.2.16/' + COMMIT
FLAGS = {'--pool-workers': 'pool_workers', '--kv-resident': 'kv_resident',
         '--prefill': 'prefill', '--kv-grow': 'kv_grow'}


def candidates(baseline, facts):
    allowed = {'backend', 'family', 'gpu_count', 'vram_mib', 'ram_gib',
               'logical_threads', 'workers', 'hybrid_experts'}
    if not isinstance(facts, dict) or set(facts) != allowed:
        raise ValueError('explicit bounded Strata machine facts required (unknown is not zero)')
    if facts['backend'] not in ('cuda', 'hip', 'sycl', 'cpu', 'metal') or facts['family'] not in ('qwen36', 'flash-next'):
        raise ValueError('unsupported Strata rule context')
    for field, maximum in [('gpu_count', 16), ('vram_mib', 1048576), ('ram_gib', 1048576), ('logical_threads', 1024), ('workers', 1024)]:
        value = facts[field]
        if type(value) is not int or not 1 <= value <= maximum:
            raise ValueError('unknown or out-of-range Strata capacity: ' + field)
    if type(facts['hybrid_experts']) is not bool:
        raise ValueError('explicit hybrid_experts required')
    ctx = Context(backend=facts['backend'], family=facts['family'], gpu_count=facts['gpu_count'],
                  vram_mib=facts['vram_mib'], ram_gib=facts['ram_gib'],
                  logical_threads=facts['logical_threads'], context_tokens=baseline['context'],
                  facts={'workers': facts['workers'], 'hybrid_experts': facts['hybrid_experts']},
                  engine_flags=tuple(FLAGS))
    planned, skipped = plan_arms(ctx, mode='quick')
    result = []
    for item in planned:
        if item.env or item.arm.answer != 'exact' or set(item.args) - set(FLAGS):
            skipped.append({'id': item.arm.id, 'reason': 'outside ModelDock typed exact-only adapter'})
            continue
        deployment = dict(baseline)
        for flag, value in item.args.items():
            deployment[FLAGS[flag]] = value
        if deployment != baseline:
            result.append({'rule_id': item.arm.id, 'deployment': deployment,
                           'extra_ram_mib_estimate': item.arm.ram_delta_mib})
    return {'source_commit': COMMIT, 'kind': 'native_deterministic_rules_not_AI',
            'input_proof': 'declared_not_measured', 'candidates': result[:8], 'skipped': skipped,
            'limitations': ['ModelDock owns all serialized measurement and cleanup',
                            'not upstream WorkerSession or native CLI auto-save',
                            'external Agent decides trial or stop; rules do not choose recommendation']}
