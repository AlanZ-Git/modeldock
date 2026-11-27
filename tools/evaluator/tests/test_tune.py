import json
import pathlib
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1]))
from evaluator import digest, read_checkpoint, save_checkpoint
from tune import Tuner, OpenAIAgent, eligible, summarize, validate_deployment, validate_spec


def spec(mode='fixed_speed'):
    return {'mode': mode, 'artifact_id': 'approved', 'artifact_manifest_digest': 'sha',
            'baseline': {'context': 4096, 'gpu_layers': 0},
            'request': {'template_version': 'synthetic-v1', 'parameters': {'max_tokens': 8}},
            'fixture': {'fixture_id': 'synthetic', 'messages': [{'role': 'user', 'content': 'test'}], 'synthetic_contains': 'synthetic'},
            'context_bounds': [2048, 8192], 'target_context': 4096,
            'gpu_free_margin_mib': 128, 'gpu_devices': [0] if mode == 'context_search' else [],
            'max_trials': 4, 'wall_seconds': 300, 'attempt_seconds': 20, 'cleanup_seconds': 5,
            'max_tokens': 100, 'max_bytes': 8*1048576, 'notice_ref': 'synthetic-only', 'not_before': 1}


def capabilities():
    return {'context': {'type': 'integer', 'minimum': 0, 'maximum': 1048576, 'nullable': True},
            'gpu_layers': {'type': 'integer', 'minimum': 0, 'maximum': 999, 'nullable': True},
            'tensor_overrides': {'type': 'string', 'nullable': True}}


def measured(deployment, speed=10, missing=False):
    gen = {'decode_tokens_per_second': speed, 'metric_reasons': {}}
    receipts = [{'event_type': 'receipt', 'payload': {'state': 'succeeded', 'generation': gen,
                'context_proof': {'actual_context': deployment['context'], 'requested_context': deployment['context'],
                                  'load_verified': True, 'inference_verified': True, 'target_length_verified': False}}}]
    for phase in ('load', 'inference'):
        metric = {'unit': 'bytes', 'observed': 1, 'coverage': 1, 'stale': 0, 'observed_minimum': 256*1048576}
        if missing:
            metric['observed_minimum'] = None
        receipts.append({'event_type': 'resources', 'payload': {'phase': phase, 'coverage': {'metrics': {'device.0.memory_free': metric}}}})
    return {'run_id': 'actual-' + str(deployment['context']) + '-' + str(deployment.get('gpu_layers')), 'state': 'succeeded', 'frozen_at': 1,
            'cleanup_state': 'released', 'manifest_digest': 'manifest', 'attempt_receipt_set_digest': 'receipts', 'events': receipts}


class FakeClient:
    def __init__(self):
        self.deployments = []
        self.writes = []
        self.missing = False
    def call(self, method, path, body=None):
        if path == 'fit':
            return {'available': True, 'engine_identity': 'synthetic', 'parameters': capabilities(),
                    'configuration': {'mapping_digests': {'approved': 'identity'}}}
        self.writes.append((path, body))
        if path.endswith('/analysis'):
            return {'seq': 8, 'digest': digest(body)}
        if path == 'recipes' and method == 'POST':
            self.recipe = {'recipe_id': 'recipe', 'version': 1, 'recipe': body,
                           'recipe_digest': digest(body), 'publication_state': 'draft'}
            return self.recipe
        if path == 'recipes/recipe/versions/1':
            return self.recipe
        return {'state': 'succeeded'}
    def envelope(self):
        return {'boot_id': 'boot', 'expected_revision': 1, 'idempotency_key': 'key'}
    def run(self, plan, checkpoint, dispatch_deadline=None):
        deployment = plan['execution']['candidates'][0]['deployment']
        self.deployments.append(deployment)
        save_checkpoint(checkpoint, {'outputs': {'1': {'synthetic_oracle_passed': True}},
                                     'analysis_draft': {'candidates': [{'reason': 'synthetic'}]}})
        return measured(deployment, speed=10 + deployment.get('gpu_layers', 0), missing=self.missing)
    def report(self, checkpoint, upload=False):
        return {'seq': 5, 'digest': 'analysis'}


class LocalTuner(Tuner):
    def fit_run(self, plan, checkpoint, dispatch_deadline):
        return {'run_id': 'original', 'frozen_at': 1, 'cleanup_state': 'released',
                'events': [{'event_type': 'fit_suggestion', 'payload': {'state': 'succeeded', 'deployment': {'context': 4096, 'gpu_layers': 1}, 'proof': 'estimate_only'}}]}


class TuningTests(unittest.TestCase):
    def test_real_agent_transport(self):
        seen = []
        invalid = {'action': 'trial', 'deployment': {'context': 4096, 'gpu_layers': 1},
                   'reason': 'compare measured placement', 'recommend_index': 0}
        decisions = [{'action': 'stop', 'reason': 'no improvement', 'recommend_index': None}, invalid]
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args): pass
            def do_POST(self):
                seen.append((self.headers.get('Authorization'), json.loads(self.rfile.read(int(self.headers['Content-Length'])))))
                decision = decisions.pop(0)
                self.send_response(200); self.end_headers()
                self.wfile.write(json.dumps({'choices': [{'finish_reason': 'stop', 'message': {'content': json.dumps(decision)}}]}).encode())
        server = HTTPServer(('127.0.0.1', 0), Handler)
        thread = threading.Thread(target=server.serve_forever); thread.start()
        try:
            with tempfile.TemporaryDirectory() as directory:
                client = FakeClient(); tuner = LocalTuner(client, directory)
                tuner.start(spec()); obs = tuner.step()
                agent = OpenAIAgent('http://127.0.0.1:%d/v1/chat/completions' % server.server_port, 'test-agent', 'synthetic-key')
                result = agent(obs)
                self.assertEqual(result['action'], 'stop')
                self.assertEqual(seen[0][0], 'Bearer synthetic-key')
                request = seen[0][1]
                self.assertEqual(request['model'], 'test-agent')
                exported = json.loads(request['messages'][1]['content'])
                self.assertEqual(exported, obs)
                branches = exported['decision_schema']['oneOf']
                self.assertEqual(len(branches), 2)
                for branch, action, fields in zip(branches, ('trial', 'stop'),
                        ({'action', 'deployment', 'reason'}, {'action', 'recommend_index', 'reason'})):
                    self.assertEqual(branch['type'], 'object')
                    self.assertEqual(branch['properties']['action']['const'], action)
                    self.assertEqual(set(branch['properties']), fields)
                    self.assertEqual(set(branch['required']), fields)
                    self.assertIs(branch['additionalProperties'], False)
                self.assertEqual(branches[0]['properties']['deployment']['type'], 'object')
                self.assertEqual(branches[1]['properties']['recommend_index']['type'], ['integer', 'null'])
                prompt = request['messages'][0]['content']
                self.assertIn('oneOf', prompt)
                self.assertIn('omit recommend_index entirely', prompt)
                self.assertIn('omit deployment entirely', prompt)
                rejected = agent(obs)
                self.assertEqual(rejected, invalid)  # Never sanitize a mixed-shape response.
                with self.assertRaises(ValueError):
                    tuner.decide(rejected, digest(obs))
                self.assertEqual(tuner.step(), obs)
                self.assertEqual(len(client.deployments), 1)
        finally:
            server.shutdown(); thread.join(); server.server_close()

    def test_fixed_and_context_agent_decision_loop(self):
        for mode in ('fixed_speed', 'context_search'):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as directory:
                client = FakeClient(); tuner = LocalTuner(client, directory)
                tuner.start(spec(mode))
                obs = tuner.step()
                self.assertEqual(len(obs['trials']), 1)
                next_config = {'context': 4096 if mode == 'fixed_speed' else 8192, 'gpu_layers': 1}
                decision = {'action': 'trial', 'reason': 'Compare official placement or larger context with actual margin', 'deployment': next_config}
                tuner.decide(decision, digest(obs))
                obs2 = tuner.step()
                self.assertEqual(len(client.deployments), 2)
                self.assertFalse(obs2['trials'][1]['context_proof']['target_length_verified'])
                tuner.decide({'action': 'stop', 'reason': 'Measured tradeoff, not optimum', 'recommend_index': 1}, digest(obs2))
                state = read_checkpoint(tuner.path)
                self.assertTrue(state['recommendation']['improvement_observed'])
                tuner.persist_recipe()
                self.assertTrue(any(p == 'recipes' for p, _ in client.writes))
                self.assertTrue(any(p.endswith('/analysis') for p, _ in client.writes))
                tuner.restore()
                self.assertTrue(any(p == 'evaluation-runs/original/restore' for p, _ in client.writes))

    def test_no_improvement_failures_and_unknown_margin(self):
        with tempfile.TemporaryDirectory() as directory:
            client = FakeClient(); client.missing = True
            tuner = LocalTuner(client, directory); tuner.start(spec('context_search'))
            obs = tuner.step()
            self.assertIsNone(obs['trials'][0]['gpu_free_observed_minimum_bytes']['device.0.memory_free'])
            self.assertFalse(eligible(obs['trials'][0], spec('context_search')))
            self.assertIsNone(obs['trials'][0]['margin_satisfied'])
            self.assertTrue(obs['trials'][0]['margin_reason'])
            with self.assertRaises(ValueError):
                tuner.decide({'action': 'stop', 'reason': 'cannot assert unknown margin', 'recommend_index': 0}, digest(obs))
            tuner.decide({'action': 'stop', 'reason': 'No usable measured context; preserve failure/unknown evidence', 'recommend_index': None}, digest(obs))
            tuner.persist_recipe()
            self.assertFalse(any(p == 'recipes' for p, _ in client.writes))
            self.assertTrue(read_checkpoint(tuner.path)['recommendation']['reason'])
        failed = measured({'context': 4096}); failed['events'][0]['payload']['state'] = 'failed'
        trial = summarize(failed, {'context': 4096}, spec())
        self.assertEqual(trial['state'], 'failed')
        self.assertFalse(eligible(trial, spec()))
        failed['events'] = []
        trial = summarize(failed, {'context': 4096}, spec())
        self.assertIsNone(trial['generation']['decode_tokens_per_second'])
        self.assertTrue(trial['generation']['metric_reasons']['decode_tokens_per_second'])
        self.assertTrue(trial['context_proof']['reason'])

    def test_reject_agent_escape_shrink_stale_and_duplicate(self):
        for deployment in ({'context': 2048}, {'context': 4096, 'extra_args': ['sh']}, {'context': 4096, 'tensor_overrides': '.*=CPU'}, {'context': True}):
            with self.assertRaises(ValueError):
                validate_deployment(deployment, capabilities(), spec())
        with tempfile.TemporaryDirectory() as directory:
            tuner = LocalTuner(FakeClient(), directory); tuner.start(spec()); obs = tuner.step()
            with self.assertRaises(ValueError):
                tuner.decide({'action': 'stop', 'reason': 'x', 'recommend_index': None}, 'stale')
            with self.assertRaises(ValueError):
                tuner.decide({'action': 'trial', 'reason': 'repeat', 'deployment': spec()['baseline']}, digest(obs))
            self.assertEqual(tuner.step(), obs)

    def test_explicit_global_bounds(self):
        for key, value in [('max_trials', 17), ('wall_seconds', 0), ('gpu_devices', []), ('max_bytes', 0)]:
            document = spec('context_search'); document[key] = value
            with self.assertRaises(ValueError): validate_spec(document)
        with tempfile.TemporaryDirectory() as directory:
            document = spec(); document['max_trials'] = 1
            tuner = LocalTuner(FakeClient(), directory); tuner.start(document)
            state = tuner.step()
            self.assertEqual(state['phase'], 'done')
            self.assertIsNone(state['recommendation']['trial_index'])
            self.assertEqual(len(state['trials']), 1)


class RecoveryTests(unittest.TestCase):
    def test_recipe_readback_failure_resumes_get_not_post(self):
        with tempfile.TemporaryDirectory() as directory:
            client = FakeClient(); tuner = LocalTuner(client, directory)
            tuner.start(spec()); obs = tuner.step()
            tuner.decide({'action': 'stop', 'reason': 'Baseline is measured, no gain claimed', 'recommend_index': 0}, digest(obs))
            original = client.call
            def changed(method, path, body=None):
                value = original(method, path, body)
                if path == 'recipes/recipe/versions/1':
                    return dict(value, recipe_digest='mismatch')
                return value
            client.call = changed
            with self.assertRaisesRegex(ValueError, 'readback'):
                tuner.persist_recipe()
            state = read_checkpoint(tuner.path)
            self.assertNotIn('recipe', state)
            self.assertTrue(state['recipe_created'])
            client.call = original
            saved = LocalTuner(client, directory).persist_recipe()
            self.assertEqual(saved['recipe_digest'], digest(saved['recipe']))
            self.assertEqual(sum(p == 'recipes' for p, _ in client.writes), 1)
            self.assertEqual(tuner.persist_recipe(), saved)

    def test_explicit_session_lock_and_bad_shapes(self):
        with tempfile.TemporaryDirectory() as directory:
            tuner = LocalTuner(FakeClient(), directory)
            with tuner.exclusive():
                with self.assertRaises(FileExistsError):
                    with tuner.exclusive(): pass
            self.assertFalse((pathlib.Path(directory) / 'caller.lock').exists())
            for value in (None, [], {}, dict(spec(), baseline=None), dict(spec(), gpu_devices=[{}])):
                with self.assertRaises(ValueError): tuner.start(value)

    def test_resume_cannot_dispatch_past_original_overall_bound(self):
        import time
        import urllib.error
        from evaluator import Client
        class NoDispatch(Client):
            def envelope(self): return {'boot_id': 'boot', 'expected_revision': 1, 'idempotency_key': 'original'}
            def call(self, method, path, body=None, **kwargs):
                if method == 'GET' and path.startswith('evaluation-runs?'):
                    raise urllib.error.HTTPError(path, 404, 'missing', {}, None)
                raise AssertionError('must not dispatch or replay ' + method + ' ' + path)
        with tempfile.TemporaryDirectory() as directory:
            tuner = LocalTuner(FakeClient(), directory); state = tuner.start(spec())
            plan = tuner.plan(state, spec()['baseline'])
            client = NoDispatch('http://127.0.0.1', 'router', 'synthetic')
            checkpoint = pathlib.Path(directory) / 'pending.json'
            for _ in range(2):
                with self.assertRaises(TimeoutError):
                    client.run(plan, checkpoint, dispatch_deadline=time.time()+1)
            self.assertEqual(read_checkpoint(checkpoint)['request']['idempotency_key'], 'original')
            fit = Tuner(client, directory)
            with self.assertRaises(TimeoutError):
                fit.fit_run(plan, pathlib.Path(directory) / 'pending-fit.json', time.time()+1)


if __name__ == '__main__': unittest.main()
