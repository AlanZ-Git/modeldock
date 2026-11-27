"""Isolated real-manager/HTTP + mock-AI transport fixture. Not real AI/GPU evidence."""
import copy
import json
import pathlib
import sys
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

from evaluator import Client, read_checkpoint
from tune import Tuner, OpenAIAgent


def main():
    origin, directory, key, artifact_id, artifact_digest = sys.argv[1:]
    calls = []
    class AgentFixture(BaseHTTPRequestHandler):
        def log_message(self, *args): pass
        def do_POST(self):
            request = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
            observation = json.loads(request['messages'][1]['content'])
            assert 'private synthetic prompt' not in json.dumps(observation)
            trials = observation['trials']
            assert trials and trials[-1]['context_proof']['load_verified']
            assert trials[-1]['context_proof']['inference_verified']
            assert not trials[-1]['context_proof']['target_length_verified']
            calls.append(observation)
            if len(trials) == 1:
                deployment = dict(trials[0]['deployment'], threads=1)
                if observation['mode'] == 'context_search': deployment['context'] = 4096
                decision = {'action': 'trial', 'deployment': deployment, 'reason': 'Fixture comparison after reading actual run evidence'}
            else:
                decision = {'action': 'stop', 'recommend_index': 0 if observation['mode'] == 'fixed_speed' else None,
                            'reason': 'No improvement' if observation['mode'] == 'fixed_speed' else 'GPU margin unavailable; no usable-context recommendation'}
            self.send_response(200); self.end_headers()
            self.wfile.write(json.dumps({'choices': [{'finish_reason': 'stop', 'message': {'content': json.dumps(decision)}}]}).encode())
    server = HTTPServer(('127.0.0.1', 0), AgentFixture)
    thread = threading.Thread(target=server.serve_forever); thread.start()
    try:
        client = Client(origin, 'router', key, timeout=30)
        for mode in ('fixed_speed', 'context_search'):
            tuner = Tuner(client, pathlib.Path(directory) / mode)
            spec = {'mode': mode, 'artifact_id': artifact_id, 'artifact_manifest_digest': artifact_digest,
                    'baseline': {'context': 2048, 'gpu_layers': 0},
                    'request': {'template_version': 'synthetic-v1', 'parameters': {'max_tokens': 8}},
                    'fixture': {'fixture_id': 'synthetic', 'messages': [{'role': 'user', 'content': 'private synthetic prompt'}], 'synthetic_contains': 'synthetic'},
                    'context_bounds': [2048, 4096], 'target_context': 2048,
                    'gpu_free_margin_mib': 128, 'gpu_devices': [0] if mode == 'context_search' else [],
                    'max_trials': 4, 'wall_seconds': 180, 'attempt_seconds': 20, 'cleanup_seconds': 5,
                    'max_tokens': 100, 'max_bytes': 8*1048576, 'notice_ref': 'isolated-synthetic-notice', 'not_before': 1}
            with tuner.exclusive():
                tuner.start(spec)
                tuner.drive(OpenAIAgent('http://127.0.0.1:%d/v1/chat/completions' % server.server_port, 'mock-agent-only', 'synthetic-key'))
                state = read_checkpoint(tuner.path)
                assert len(state['trials']) == 2
                assert state['trials'][0]['generation']['decode_tokens_per_second'] == 20
                if mode == 'fixed_speed':
                    assert state['recommendation']['improvement_observed'] is False
                    assert state['recipe']['recipe_id']
                    # Publication is explicitly not automatic.
                    recipe_id = state['recipe']['recipe_id']
                    assert client.call('GET', f'recipes/{recipe_id}/versions/1')['publication_state'] != 'published'
                else:
                    assert state['recommendation']['trial_index'] is None
                    assert state['trials'][1]['margin_satisfied'] is None
                    assert state['trials'][1]['gpu_free_observed_minimum_bytes']['device.0.memory_free'] is None
                assert state['conclusion_event']['seq']
                assert tuner.restore()['state'] == 'succeeded'
                assert tuner.restore()['state'] == 'succeeded'
        assert len(calls) == 4
        print(json.dumps({'modes': ['fixed_speed', 'context_search'], 'agent_http_calls': len(calls),
                          'proof': 'synthetic_manager_and_mock_AI_only', 'restore': 'explicit_configuration_only'}))
    finally:
        server.shutdown(); thread.join(); server.server_close()


if __name__ == '__main__': main()
