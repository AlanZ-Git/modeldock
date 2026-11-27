"""External AI GGUF tuner. No shell, engine download, manager-side AI keys or daemon.

The Agent chooses; this module only enforces bounds, executes existing N1 runs and
checks evidence. Use step/decide for any external Agent, or run --export-to-ai for
an explicitly authorized OpenAI-compatible client-side Agent.
"""
import argparse
from contextlib import contextmanager
import copy
import json
import math
import os
import pathlib
import time
import urllib.parse
import urllib.request
import uuid

try:
    from .evaluator import Client, NoRedirect, canonical, digest, read_checkpoint, save_checkpoint
except ImportError:
    from evaluator import Client, NoRedirect, canonical, digest, read_checkpoint, save_checkpoint


def integer(value, lo, hi):
    return type(value) is int and lo <= value <= hi


def validate_deployment(value, capabilities, spec, fit=None):
    if not isinstance(value, dict) or not value or set(value) - set(capabilities):
        raise ValueError('deployment contains non-whitelisted parameters')
    for key, item in value.items():
        cap = capabilities[key]
        if item is None and cap['nullable']:
            continue
        if cap['type'] == 'integer':
            valid = integer(item, cap['minimum'], cap['maximum'])
        elif cap['type'] == 'boolean':
            valid = type(item) is bool
        else:
            # Only reuse exact official placement suggestions; the Agent cannot
            # invent regexes, devices, INI, file paths or arbitrary argv.
            valid = (isinstance(item, str) and
                     (item in cap.get('enum', []) or
                      key in ('tensor_split', 'tensor_overrides') and
                      fit is not None and item == fit.get(key)))
        if not valid:
            raise ValueError('unsupported deployment value: ' + key)
    context = value.get('context')
    lo, hi = spec['context_bounds']
    if not integer(context, lo, hi):
        raise ValueError('explicit context outside caller bounds (no silent shrink)')
    if spec['mode'] == 'fixed_speed' and context != spec['target_context']:
        raise ValueError('fixed target context changed')
    if value.get('kv_type_v') not in (None, 'f32', 'f16', 'bf16') and value.get('flash_attention') is not True:
        raise ValueError('quantized V requires explicit flash_attention')
    if value.get('ubatch', 0) and value.get('batch', 0) and value['ubatch'] > value['batch']:
        raise ValueError('ubatch exceeds batch')
    return copy.deepcopy({k: v for k, v in value.items() if v is not None})


def validate_spec(spec):
    required = {'mode', 'artifact_id', 'artifact_manifest_digest', 'baseline', 'request',
                'fixture', 'context_bounds', 'target_context', 'gpu_free_margin_mib',
                'gpu_devices', 'max_trials', 'wall_seconds', 'attempt_seconds',
                'cleanup_seconds', 'max_tokens', 'max_bytes', 'notice_ref', 'not_before'}
    if not isinstance(spec, dict) or set(spec) - {'engine', 'strata_context'} != required or spec.get('engine', 'llama_cpp') not in ('llama_cpp', 'strata') or spec['mode'] not in ('fixed_speed', 'context_search'):
        raise ValueError('explicit bounded tuning spec required')
    if (not isinstance(spec['baseline'], dict) or not isinstance(spec['request'], dict)
            or not isinstance(spec['request'].get('parameters'), dict)
            or not isinstance(spec['artifact_id'], str) or not spec['artifact_id']
            or not isinstance(spec['artifact_manifest_digest'], str) or not spec['artifact_manifest_digest']
            or not isinstance(spec['notice_ref'], str) or not 1 <= len(spec['notice_ref']) <= 2048
            or not integer(spec['not_before'], 0, int(time.time()*1000))):
        raise ValueError('invalid artifact, request or delivered notice')
    if (not isinstance(spec['context_bounds'], list) or len(spec['context_bounds']) != 2
            or not all(integer(n, 1, 1048576) for n in spec['context_bounds'])
            or spec['context_bounds'][0] > spec['context_bounds'][1]
            or not integer(spec['target_context'], *spec['context_bounds'])
            or not integer(spec['max_trials'], 1, 16)
            or not integer(spec['cleanup_seconds'], 1, 30)
            or not integer(spec['attempt_seconds'], spec['cleanup_seconds'] + 1, 1800)
            or not integer(spec['wall_seconds'], spec['attempt_seconds'] + spec['cleanup_seconds'], 7200)
            or not integer(spec['max_tokens'], 1, 1048576)
            or not integer(spec['max_bytes'], 65536, 268435456)
            or not integer(spec['gpu_free_margin_mib'], 0, 1048576)):
        raise ValueError('invalid finite tuning bounds')
    devices = spec['gpu_devices']
    if (not isinstance(devices, list) or len(devices) > 16
            or not all(integer(n, 0, 15) for n in devices) or len(set(devices)) != len(devices)
            or spec['mode'] == 'context_search' and not devices):
        raise ValueError('context search requires explicit observed GPU device indices')
    if (not isinstance(spec['fixture'], dict) or set(spec['fixture']) != {'messages', 'fixture_id', 'synthetic_contains'}
            or not spec['fixture']['synthetic_contains'] or not spec['fixture']['messages']
            or not spec['notice_ref'] or spec['not_before'] > int(time.time()*1000)):
        raise ValueError('delivered notice and explicit synthetic fixture required')
    if len(canonical(spec)) > 524288:
        raise ValueError('spec byte limit')
    tokens = spec['request'].get('parameters', {}).get('max_tokens')
    if not integer(tokens, 1, min(32768, spec['max_tokens'])):
        raise ValueError('bounded request max_tokens required')


def summarize(run, deployment, spec):
    receipts = [e['payload'] for e in run.get('events', []) if e['event_type'] == 'receipt']
    receipt = receipts[0] if len(receipts) == 1 else {}
    gen = receipt.get('generation', {})
    proof = receipt.get('context_proof', {'reason': 'attempt_receipt_unavailable'})
    metric_keys = ('prompt_tokens', 'completion_tokens', 'prompt_tokens_per_second',
                   'decode_tokens_per_second', 'prompt_ms', 'decode_ms', 'duration_ms')
    generation = {k: gen.get(k) for k in metric_keys}
    generation['metric_reasons'] = dict(gen.get('metric_reasons') or {})
    for key in metric_keys:
        if generation[key] is None:
            generation['metric_reasons'].setdefault(key, 'measurement_unavailable')
    free, reasons = {}, {}
    for device in spec['gpu_devices']:
        key = f'device.{device}.memory_free'
        minima = []
        for phase in ('load', 'inference'):
            phases = [e['payload'] for e in run.get('events', [])
                      if e['event_type'] == 'resources' and e['payload']['phase'] == phase]
            metrics = [p['coverage']['metrics'].get(key, {}) for p in phases]
            valid = [m.get('observed_minimum') for m in metrics
                     if m.get('unit') == 'bytes' and m.get('observed', 0) > 0
                     and m.get('coverage') == 1 and m.get('stale', 0) == 0
                     and m.get('observed_minimum') is not None]
            if not metrics or len(valid) != len(metrics):
                reasons[key] = 'fresh_complete_load_and_inference_samples_unavailable'
                break
            minima.extend(valid)
        free[key] = min(minima) if key not in reasons and minima else None
    margin = (all(v >= spec['gpu_free_margin_mib'] * 1048576 for v in free.values())
              if free and all(v is not None for v in free.values()) else None)
    return {'run_id': run['run_id'], 'manifest_digest': run.get('manifest_digest'),
            'attempt_receipt_set_digest': run.get('attempt_receipt_set_digest'),
            'deployment': deployment, 'state': receipt.get('state', run['state']),
            'cleanup_state': run['cleanup_state'], 'error_code': receipt.get('error_code'),
            'context_proof': proof, 'generation': generation,
            'gpu_free_observed_minimum_bytes': free, 'gpu_metric_reasons': reasons,
            'margin_satisfied': margin,
            'margin_reason': '' if margin is not None else ('gpu_devices_not_requested' if not free
                              else 'fresh_complete_load_and_inference_samples_unavailable'),
            'limitations': ['synthetic_only', 'observations_not_continuous_memory_guarantee',
                            'load_and_inference_not_full_target_length_unless_proved']}


def eligible(trial, spec):
    p = trial['context_proof']
    if (trial['state'] != 'succeeded' or trial['cleanup_state'] != 'released'
            or not trial.get('synthetic_oracle_passed') or not p.get('load_verified')
            or not p.get('inference_verified')):
        return False
    if spec['mode'] == 'context_search':
        return trial['margin_satisfied'] is True
    speed = trial['generation'].get('decode_tokens_per_second')
    return type(speed) in (int, float) and math.isfinite(speed) and speed > 0


class Tuner:
    def __init__(self, client, directory):
        self.client = client
        self.directory = pathlib.Path(directory)
        self.path = self.directory / 'tuning.json'

    @contextmanager
    def exclusive(self):
        """One caller per private session, including while external AI is deciding.

        A crashed caller leaves a lock for explicit operator inspection, not an
        automatic lease stealing/replay. The server reservation remains authority.
        """
        self.directory.mkdir(mode=0o700, parents=True, exist_ok=True)
        path = self.directory / 'caller.lock'
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        try:
            os.write(fd, str(os.getpid()).encode())
            yield self
        finally:
            os.close(fd)
            path.unlink()

    def save(self, state):
        save_checkpoint(self.path, state)

    def start(self, spec):
        validate_spec(spec)
        spec = copy.deepcopy(spec)
        spec['request'].setdefault('system_prefix', '')
        spec['baseline'] = {k: v for k, v in spec['baseline'].items() if v is not None}
        if self.path.exists():
            state = read_checkpoint(self.path)
            if state['spec_digest'] != digest(spec):
                raise ValueError('immutable session spec mismatch')
            return state
        # Capability and schema validation precede reservation/resource use.
        cap = self.client.call('GET', 'fit')
        strata = spec.get('engine') == 'strata'
        rules = None
        if strata:
            try:
                from .strata_adapter import candidates, IDENTITY
            except ImportError:
                from strata_adapter import candidates, IDENTITY
            rules = candidates(spec['baseline'], spec.get('strata_context'))
            cap['parameters'] = cap['engine_parameters']['strata']
            cap['engine_identity'] = IDENTITY
        elif not cap['available']:
            raise ValueError('official fit unsupported: ' + cap['reason'])
        if spec['artifact_id'] not in cap.get('configuration', {}).get('mapping_digests', {}):
            raise ValueError('register approved artifact before tuning so original configuration can be restored')
        baseline = validate_deployment(spec['baseline'], cap['parameters'], spec)
        if baseline['context'] != spec['target_context']:
            raise ValueError('baseline must declare caller target_context')
        state = {'schema_version': 1, 'spec': spec, 'spec_digest': digest(spec),
                 'capability': cap, 'trials': [], 'decisions': [], 'phase': 'fit',
                 'deadline': time.time() + spec['wall_seconds'],
                 'reserved_tokens': 1, 'reserved_bytes': 65536, 'fit': None,
                 'pending': {'deployment': baseline, 'kind': 'fit', 'index': 0}}
        self.directory.mkdir(mode=0o700, parents=True, exist_ok=True)
        if strata:
            state.update(native_rules=rules, phase='baseline', reserved_tokens=0, reserved_bytes=0, pending=None)
            self.reserve(state, baseline)
        self.save(state)
        return state

    def plan(self, state, deployment, fit=False):
        spec = state['spec']
        candidate = {'candidate_id': 'trial', 'artifact_id': spec['artifact_id'],
                     'artifact_manifest_digest': spec['artifact_manifest_digest'],
                     'deployment': deployment, 'request': spec['request']}
        if spec.get('engine') == 'strata':
            candidate['engine'] = 'strata'
        ranges = {k: [v, v] for k, v in deployment.items() if type(v) is int}
        execution = {'candidates': [candidate], 'wall_seconds': min(1800, spec['attempt_seconds'] + spec['cleanup_seconds']),
                     'attempt_seconds': spec['attempt_seconds'], 'cleanup_seconds': spec['cleanup_seconds'],
                     'budget': {'requests': 1, 'tokens': 1 if fit else spec['request']['parameters']['max_tokens'],
                                'bytes': 65536 if fit else min(1048576, spec['max_bytes'] - state['reserved_bytes'] + state.get('last_bytes', 0))},
                     'notice_ref': spec['notice_ref'], 'not_before': spec['not_before'],
                     'fixture_version': 'agent-tune-v1', 'purpose': 'synthetic_only',
                     'parameter_ranges': ranges}
        if spec.get('engine') == 'strata':
            arm = next((a for a in state['native_rules']['candidates'] if a['deployment'] == deployment), None)
            execution['required_capacity'] = {'ram_mib': max(1, 1 + (arm['extra_ram_mib_estimate'] or 0)) if arm else 1, 'gpu_free_mib': {}}
        if fit:
            execution['fit'] = {'gpu_free_margin_mib': spec['gpu_free_margin_mib']}
        return {'execution': execution, 'fixtures': {'trial': spec['fixture']}}

    def fit_run(self, plan, checkpoint, dispatch_deadline):
        if checkpoint.exists():
            cache = read_checkpoint(checkpoint)
        else:
            cache = {'request': dict(plan['execution'], **self.client.envelope())}
            save_checkpoint(checkpoint, cache)
        if not cache.get('run_id'):
            import urllib.error
            query = urllib.parse.urlencode({'key': cache['request']['idempotency_key'],
                                            'accepted_boot': cache['request']['boot_id']})
            try:
                run = self.client.call('GET', 'evaluation-runs?' + query)
            except urllib.error.HTTPError as error:
                if error.code != 404:
                    raise
                error.close()
                if time.time() + cache['request']['wall_seconds'] >= dispatch_deadline:
                    raise TimeoutError('overall tuning deadline; insufficient time for a new fit')
                run = self.client.call('POST', 'evaluation-runs', cache['request'])
            cache['run_id'] = run['run_id']
            save_checkpoint(checkpoint, cache)
        return self.client.poll('evaluation-runs/' + cache['run_id'], lambda v: v.get('frozen_at'),
                                time.monotonic() + plan['execution']['wall_seconds'] + 40,
                                heartbeat_run=cache['run_id'])

    def step(self):
        state = read_checkpoint(self.path)
        if state['phase'] == 'done':
            return state
        if state.get('pending'):
            pending = state['pending']
            checkpoint = self.directory / ('fit.json' if pending['kind'] == 'fit' else f"trial-{pending['index']}.json")
            # Save the exact plan before dispatch; restarts never recalculate byte
            # budgets/envelopes or replace the immutable accepted manifest.
            if 'plan' not in pending:
                pending['plan'] = self.plan(state, pending['deployment'], pending['kind'] == 'fit')
                self.save(state)
            plan = pending['plan']
            run = (self.fit_run(plan, checkpoint, state['deadline']) if pending['kind'] == 'fit'
                   else self.client.run(plan, checkpoint, dispatch_deadline=state['deadline']))
            if not run.get('frozen_at') or run['cleanup_state'] != 'released':
                raise ValueError('cleanup not confirmed; no subsequent candidate admission')
            if pending['kind'] == 'fit':
                events = [e['payload'] for e in run['events'] if e['event_type'] == 'fit_suggestion']
                state['fit'] = events[-1] if events else {'state': 'failed', 'deployment': None, 'error_code': 'fit_receipt_unavailable'}
                state['restore_run_id'] = run['run_id']
                state['fit_run_id'] = run['run_id']
                state['pending'] = None
                state['phase'] = 'baseline'
                self.save(state)
                self.reserve(state, state['spec']['baseline'])
                return self.step()
            state.setdefault('restore_run_id', run['run_id'])
            trial = summarize(run, pending['deployment'], state['spec'])
            report = self.client.report(checkpoint, upload=True)
            cache = read_checkpoint(checkpoint)
            trial['synthetic_oracle_passed'] = cache.get('outputs', {}).get('1', {}).get('synthetic_oracle_passed') is True
            trial['findings'] = {'findings_seq': report['seq'], 'findings_digest': report['digest']}
            state['trials'].append(trial)
            state['pending'] = None
            state['phase'] = 'decision'
            self.save(state)
        if self.exhausted(state):
            return self.finish(state, None, 'explicit_budget_exhausted')
        return self.observation(state)

    def exhausted(self, state):
        spec = state['spec']
        return (len(state['trials']) >= spec['max_trials']
                or time.time() + spec['attempt_seconds'] + spec['cleanup_seconds'] >= state['deadline']
                or state['reserved_tokens'] + spec['request']['parameters']['max_tokens'] > spec['max_tokens']
                or state['reserved_bytes'] >= spec['max_bytes'])

    def reserve(self, state, deployment):
        if self.exhausted(state):
            self.finish(state, None, 'explicit_budget_exhausted')
            return False
        size = min(1048576, state['spec']['max_bytes'] - state['reserved_bytes'])
        state['reserved_tokens'] += state['spec']['request']['parameters']['max_tokens']
        state['reserved_bytes'] += size
        state['last_bytes'] = size
        state['pending'] = {'deployment': deployment, 'kind': 'measurement', 'index': len(state['trials'])}
        state['phase'] = 'measurement'
        self.save(state)
        return True

    @staticmethod
    def observation(state):
        # No file paths, prompts, generated content, config mappings or credentials
        # are exported. Request settings are bounded numeric sampling controls only.
        return {'schema_version': 1, 'decision_index': len(state['decisions']),
                'mode': state['spec']['mode'], 'context_bounds': state['spec']['context_bounds'],
                'target_context': state['spec']['target_context'],
                'gpu_free_margin_mib': state['spec']['gpu_free_margin_mib'],
                'parameters': state['capability']['parameters'], 'fit': state['fit'],
                'native_rules': state.get('native_rules'),
                'trials': state['trials'], 'max_trials': state['spec']['max_trials'],
                'decision_schema': {'oneOf': [
                    {'type': 'object', 'additionalProperties': False,
                     'required': ['action', 'deployment', 'reason'],
                     'properties': {'action': {'const': 'trial'},
                                    'deployment': {'type': 'object', 'required': ['context'],
                                                   'description': 'Only advertised parameters within mode/context bounds; not a recommendation'},
                                    'reason': {'type': 'string', 'minLength': 1, 'maxLength': 2048,
                                               'description': 'Tradeoff explanation, at most 2048 UTF-8 bytes'}}},
                    {'type': 'object', 'additionalProperties': False,
                     'required': ['action', 'recommend_index', 'reason'],
                     'properties': {'action': {'const': 'stop'},
                                    'recommend_index': {'type': ['integer', 'null'], 'minimum': 0,
                                                        'description': 'Eligible measured zero-based trial index, or null for no recommendation'},
                                    'reason': {'type': 'string', 'minLength': 1, 'maxLength': 2048,
                                               'description': 'Tradeoff explanation, at most 2048 UTF-8 bytes'}}}]},
                'limitations': ['not_global_optimum', 'no_quality_lossless_claim',
                                'target_length_verified_is_separate_from_load_and_inference']}

    def decide(self, decision, observation_digest):
        state = read_checkpoint(self.path)
        if state['phase'] != 'decision' or digest(self.observation(state)) != observation_digest:
            raise ValueError('stale Agent decision')
        if not isinstance(decision, dict) or not isinstance(decision.get('reason'), str) or not 1 <= len(decision['reason'].encode()) <= 2048:
            raise ValueError('structured Agent explanation required')
        if decision.get('action') == 'stop' and set(decision) == {'action', 'reason', 'recommend_index'}:
            index = decision['recommend_index']
            if index is not None and (not integer(index, 0, len(state['trials'])-1) or not eligible(state['trials'][index], state['spec'])):
                raise ValueError('recommendation lacks actual eligible evidence')
            state['decisions'].append({'observation_digest': observation_digest, 'decision': decision})
            return self.finish(state, index, decision['reason'])
        if decision.get('action') != 'trial' or set(decision) != {'action', 'reason', 'deployment'}:
            raise ValueError('Agent must choose whitelisted trial or explicit stop')
        patch = validate_deployment(decision['deployment'], state['capability']['parameters'],
                                    state['spec'], (state['fit'] or {}).get('deployment'))
        if state['spec'].get('engine') == 'strata' and not any(digest(c['deployment']) == digest(patch) for c in state['native_rules']['candidates']):
            raise ValueError('Strata trial must select a bounded native rule candidate or stop')
        if any(digest(t['deployment']) == digest(patch) for t in state['trials']):
            raise ValueError('duplicate measured candidate')
        state['decisions'].append({'observation_digest': observation_digest, 'decision': decision})
        self.reserve(state, patch)
        self.save(state)
        return state

    def finish(self, state, index, reason):
        # Evidence guards are not an AI selector. No implicit best/optimum claim.
        improved = None
        if index is not None and eligible(state['trials'][0], state['spec']):
            baseline, chosen = state['trials'][0], state['trials'][index]
            key = 'context' if state['spec']['mode'] == 'context_search' else 'decode_tokens_per_second'
            improved = ((chosen['deployment'][key] > baseline['deployment'][key]) if key == 'context'
                        else chosen['generation'][key] > baseline['generation'][key])
        state.update(phase='done', pending=None, recommendation={'trial_index': index, 'reason': reason,
                     'improvement_observed': improved, 'claim': 'measured_directional_only',
                     'restore': {'method': 'POST', 'path': 'evaluation-runs/' + state['restore_run_id'] + '/restore',
                                 'configuration_only': True, 'owner_resume': False}})
        self.save(state)
        return state

    def persist_recipe(self):
        state = read_checkpoint(self.path)
        if state['phase'] != 'done':
            raise ValueError('Agent must stop before persisting recommendation')
        if not state.get('conclusion_event') and state['trials']:
            last = state['trials'][-1]
            cache = read_checkpoint(self.directory / f"trial-{len(state['trials'])-1}.json")
            findings = copy.deepcopy(cache['analysis_draft'])
            findings.update(analysis_version=2, supersedes=last['findings']['findings_seq'],
                            idempotency_key='agent-conclusion-v2', policy_version='external-agent-tune-v1',
                            stop_reason=('budget_exhausted' if state['recommendation']['reason'] == 'explicit_budget_exhausted'
                                         else 'no_practical_gain' if state['recommendation']['trial_index'] is None
                                         or state['recommendation']['improvement_observed'] is False else 'declared_coverage'))
            explanation = json.dumps({'recommendation': state['recommendation'],
                                      'evidence_runs': [t['run_id'] for t in state['trials']]}, ensure_ascii=False)
            if len(explanation.encode()) > 4000:
                raise ValueError('conclusion evidence byte bound')
            for candidate in findings['candidates']:
                candidate['reason'] = explanation
            state['conclusion_event'] = self.client.call('POST', 'evaluation-runs/' + last['run_id'] + '/analysis', findings)
            self.save(state)
        if state.get('recipe'):
            return state['recipe']
        if state.get('recipe_dispatch_pending') and not state.get('recipe_created'):
            raise ValueError('ambiguous recipe creation; inspect recipes before another dispatch')
        index = state['recommendation']['trial_index']
        # A no-recommendation conclusion is durable locally and in uploaded run
        # findings. There is no invented configuration or fake recipe evidence.
        if index is None:
            return state['recommendation']
        t = state['trials'][index]
        doc = {'artifact_id': state['spec']['artifact_id'],
               'artifact_manifest_digest': state['spec']['artifact_manifest_digest'],
               'engine_identity': state['capability']['engine_identity'], 'deployment': t['deployment'],
               'request': state['spec']['request'], 'task_tags': ['agent-tuning', state['spec']['mode']],
               'description': json.dumps({'recommendation': state['recommendation'],
                                          'runs': [v['run_id'] for v in state['trials']]}, ensure_ascii=False),
               'conclusion_level': 'synthetic_only',
               'evidence': dict(t['findings'], run_id=t['run_id'], candidate_id='trial')}
        if not state.get('recipe_created'):
            state['recipe_dispatch_pending'] = True
            self.save(state)
            state['recipe_created'] = self.client.call('POST', 'recipes', doc)
            self.save(state)
        created = state['recipe_created']
        recipe = self.client.call('GET', f"recipes/{created['recipe_id']}/versions/{created['version']}")
        if (recipe.get('recipe_id') != created['recipe_id'] or recipe.get('version') != created['version']
                or recipe.get('recipe_digest') != created['recipe_digest']
                or digest(recipe['recipe']) != created['recipe_digest']
                or any(recipe['recipe'].get(k) != v for k, v in doc.items())):
            raise ValueError('saved recommendation readback identity/content mismatch')
        state['recipe'] = recipe
        state['recipe_dispatch_pending'] = False
        self.save(state)
        return recipe

    def drive(self, agent):
        """Run serially with a real externally supplied Agent callback, never a rule-based selector."""
        while True:
            observation = self.step()
            if observation.get('phase') == 'done':
                return self.persist_recipe()
            decision = agent(observation)
            self.decide(decision, digest(observation))

    def restore(self):
        state = read_checkpoint(self.path)
        if state['phase'] != 'done':
            raise ValueError('finish or explicitly cancel/reconcile pending runs before restore')
        if not state.get('restore_request'):
            state['restore_request'] = self.client.envelope()
            self.save(state)
        result = self.client.call('POST', 'evaluation-runs/' + state['restore_run_id'] + '/restore', state['restore_request'])
        state['restore_receipt'] = result
        self.save(state)
        return result


class OpenAIAgent:
    def __init__(self, endpoint, model, key, timeout=60):
        u = urllib.parse.urlsplit(endpoint)
        if u.scheme not in ('http', 'https') or not u.netloc or u.username or u.password or u.query or u.fragment:
            raise ValueError('explicit AI endpoint required, without embedded credentials')
        self.endpoint, self.model, self.key, self.timeout = endpoint, model, key, min(timeout, 120)
        self.transport = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

    def __call__(self, observation):
        prompt = ('You are an external GGUF tuning Agent. Read actual measurements and failures. '
                  'Choose one next bounded whitelisted deployment or stop; explain speed/context/KV/memory tradeoffs. '
                  'Never claim global optimum or quality-lossless quantization. Fixed speed cannot shrink context. '
                  'Unknown metrics are not zero. Fit is only an estimate. Recommend only measured eligible trials; '
                  'context_search needs margin_satisfied true, fixed_speed needs positive decode speed; both need '
                  'synthetic_oracle_passed and load/inference proof. Return exactly one JSON object matching '
                  'one branch of observation.decision_schema.oneOf, not the schema or an enclosing object. '
                  'For action="trial", use exactly action, deployment, reason; omit recommend_index entirely, even if null. '
                  'For action="stop", use exactly action, recommend_index, reason; omit deployment entirely, even if null. '
                  'Never combine the two shapes or include any other keys. '
                  'For no improvement/insufficient evidence stop with recommend_index null. No markdown/tools/shell.')
        body = {'model': self.model, 'messages': [{'role': 'system', 'content': prompt},
                {'role': 'user', 'content': canonical(observation).decode()}],
                'response_format': {'type': 'json_object'}, 'max_tokens': 2048}
        encoded = canonical(body)
        if len(encoded) > 524288:
            raise ValueError('Agent request byte bound')
        request = urllib.request.Request(self.endpoint, encoded,
                    {'Authorization': 'Bearer ' + self.key, 'Content-Type': 'application/json'}, method='POST')
        with self.transport.open(request, timeout=self.timeout) as response:
            raw = response.read(65537)
        if len(raw) > 65536:
            raise ValueError('Agent response byte bound')
        result = json.loads(raw)
        if len(result['choices']) != 1 or result['choices'][0].get('finish_reason') != 'stop':
            raise ValueError('incomplete Agent decision')
        return json.loads(result['choices'][0]['message']['content'])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--url', default='http://127.0.0.1:8080')
    parser.add_argument('--instance', default='router')
    parser.add_argument('--directory', type=pathlib.Path, required=True)
    sub = parser.add_subparsers(dest='command', required=True)
    start = sub.add_parser('start'); start.add_argument('spec', type=pathlib.Path)
    sub.add_parser('step')
    decide = sub.add_parser('decide'); decide.add_argument('file', type=pathlib.Path); decide.add_argument('--observation-digest', required=True)
    run = sub.add_parser('run'); run.add_argument('--export-to-ai', action='store_true', required=True)
    sub.add_parser('persist'); sub.add_parser('restore'); sub.add_parser('status')
    args = parser.parse_args()
    client = Client(args.url, args.instance, os.environ.get('LLAMACTL_API_KEY', ''), timeout=60)
    tuner = Tuner(client, args.directory)
    with tuner.exclusive():
        return dispatch(args, tuner)


def dispatch(args, tuner):
    if args.command == 'start':
        result = tuner.start(read_checkpoint(args.spec))
    elif args.command == 'step':
        result = tuner.step()
        if 'decision_schema' in result:
            result = {'observation': result, 'observation_digest': digest(result)}
    elif args.command == 'decide':
        result = tuner.decide(read_checkpoint(args.file), args.observation_digest)
    elif args.command == 'persist':
        result = tuner.persist_recipe()
    elif args.command == 'restore':
        result = tuner.restore()
    elif args.command == 'status':
        result = read_checkpoint(tuner.path)
    else:
        agent = OpenAIAgent(os.environ['TUNING_AI_ENDPOINT'], os.environ['TUNING_AI_MODEL'], os.environ['TUNING_AI_KEY'])
        result = tuner.drive(agent)
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == '__main__':
    main()
