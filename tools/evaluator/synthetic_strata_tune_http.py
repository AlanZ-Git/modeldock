"""Actual ModelDock HTTP/N1 + external mock-Agent decisions, SYNTHETIC/no GPU.

An independent loopback HTTP transport reads returned evidence then selects a
real upstream rule candidate or stop. This is not an actual AI/quality benchmark.
"""
import json
import pathlib
import sys
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from evaluator import Client, read_checkpoint
from tune import Tuner, OpenAIAgent


def main():
    origin, directory, key, artifact_id, artifact_digest = sys.argv[1:]
    client = Client(origin, 'router', key, timeout=30)
    original = client.call('GET', 'fit')['configuration']
    calls = []
    class ExternalAgent(BaseHTTPRequestHandler):
        def log_message(self, *args): pass
        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
            observation = json.loads(request['messages'][1]['content'])
            assert 'SYNTHETIC private prompt' not in json.dumps(observation)
            assert observation['native_rules']['kind'] == 'native_deterministic_rules_not_AI'
            trial = observation['trials'][-1]
            assert trial['context_proof']['load_verified'] and trial['context_proof']['inference_verified']
            assert trial['cleanup_state'] == 'released'
            calls.append(observation)
            if len(observation['trials']) == 1:
                decision = {'action': 'trial', 'deployment': observation['native_rules']['candidates'][0]['deployment'],
                            'reason': 'SYNTHETIC external decision after returned actual N1 evidence'}
            else:
                decision = {'action': 'stop', 'recommend_index': 0,
                            'reason': 'SYNTHETIC comparison shows no improvement; save baseline draft only'}
            self.send_response(200); self.end_headers()
            self.wfile.write(json.dumps({'choices': [{'finish_reason': 'stop', 'message': {'content': json.dumps(decision)}}]}).encode())
    server = HTTPServer(('127.0.0.1', 0), ExternalAgent)
    thread = threading.Thread(target=server.serve_forever); thread.start()
    try:
        tuner = Tuner(client, pathlib.Path(directory))
        spec = {'engine': 'strata', 'mode': 'fixed_speed', 'artifact_id': artifact_id,
                'artifact_manifest_digest': artifact_digest, 'baseline': {'context': 4096},
                'strata_context': {'backend': 'cuda', 'family': 'qwen36', 'gpu_count': 1,
                                  'vram_mib': 24576, 'ram_gib': 64, 'logical_threads': 8,
                                  'workers': 2, 'hybrid_experts': True},
                'request': {'template_version': 'synthetic-v1', 'parameters': {'max_tokens': 8}},
                'fixture': {'fixture_id': 'synthetic', 'messages': [{'role': 'user', 'content': 'SYNTHETIC private prompt'}], 'synthetic_contains': 'SYNTHETIC'},
                'context_bounds': [4096, 4096], 'target_context': 4096,
                'gpu_free_margin_mib': 128, 'gpu_devices': [], 'max_trials': 4,
                'wall_seconds': 180, 'attempt_seconds': 20, 'cleanup_seconds': 5,
                'max_tokens': 100, 'max_bytes': 8*1048576,
                'notice_ref': 'SYNTHETIC-no-GPU', 'not_before': 1}
        with tuner.exclusive():
            tuner.start(spec)
            tuner.drive(OpenAIAgent('http://127.0.0.1:%d/v1/chat/completions' % server.server_port, 'SYNTHETIC-external-agent', 'synthetic-key'))
            state = read_checkpoint(tuner.path)
            assert len(calls) == 2 and len(state['trials']) == 2
            assert state['recommendation']['improvement_observed'] is False
            saved = state['recipe']
            exact = client.call('GET', 'recipes/%s/versions/%s' % (saved['recipe_id'], saved['version']))
            assert exact == saved and exact['publication_state'] == 'draft'
            assert exact['recipe']['engine_identity'].startswith('strata/v0.2.16/')
            assert tuner.restore()['state'] == 'succeeded'
            assert tuner.restore()['state'] == 'succeeded'  # query durable outcome, never load
            restored = client.call('GET', 'fit')['configuration']
            assert restored == original, (restored, original)
            control = client.call('GET', 'control')
            assert not control['running'] and not control.get('ready_token')
            print(json.dumps({'proof': 'SYNTHETIC HTTP/N1/mock external Agent only',
                              'measurements': 2, 'decisions': 2, 'draft_exact_readback': True,
                              'original_configuration_restored': True, 'implicit_load': False}))
    finally:
        server.shutdown(); thread.join(); server.server_close()


if __name__ == '__main__': main()
