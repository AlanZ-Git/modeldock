#!/usr/bin/env python3
"""SYNTHETIC protocol fixture only. No GPU, real model, runtime or quality proof.

Run only as a ModelDock-owned foreground child. Modes are test-only local env.
"""
import json
import os
import signal
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def flag(name, default=None):
    return sys.argv[sys.argv.index(name)+1] if name in sys.argv else default


def main():
    if '--version' in sys.argv:
        print('llmfit 1.1.20')
        return
    if 'recommend' in sys.argv:
        if sys.argv[1:] != ['recommend', '--json', '--limit', '5', '--runtime', 'llamacpp', '--min-fit', 'marginal']:
            raise SystemExit(62)
        print(json.dumps({'system': {'hostname': 'NOT_EXPORTED_SYNTHETIC'}, 'models': [
            {'name': 'SYNTHETIC/example', 'runtime': 'llama.cpp', 'fit_level': 'good',
             'best_quant': 'Q4_K_M', 'estimated_tps': 10, 'memory_required_gb': 1,
             'memory_available_gb': None, 'effective_context_length': 4096}]}))
        return
    strata = '--config' in sys.argv
    contexts, models = {}, []
    if strata:
        with open(flag('--config'), encoding='utf-8') as f:
            cfg = json.load(f)
        models = [cfg['model_name']]
        args = cfg['args']
        contexts[models[0]] = int(args[args.index('--max-tokens')+1]) if '--max-tokens' in args else 4096
    else:
        with open(flag('--models-preset'), encoding='utf-8') as f:
            for line in f:
                line = line.strip()
                if line.startswith('['):
                    models.append(line[1:-1]); contexts[models[-1]] = 4096
                elif line.startswith('ctx-size'):
                    contexts[models[-1]] = int(line.split('=', 1)[1])
    mode = os.environ.get('MODELDOCK_SYNTHETIC_MODE', '')
    capture = os.environ.get('MODELDOCK_SYNTHETIC_CAPTURE', '')
    def record(value):
        if capture:
            with open(capture, 'a', encoding='utf-8') as f:
                f.write(json.dumps(value) + '\n')
    record({'stage': 'spawn', 'engine': 'strata' if strata else 'llama_cpp',
            'cuda_visible_devices': os.environ.get('CUDA_VISIBLE_DEVICES'),
            'cuda_device_order': os.environ.get('CUDA_DEVICE_ORDER')})
    loaded = ''
    if mode == 'stubborn_tree':
        subprocess.Popen([sys.executable, '-c', 'import signal,time; signal.signal(signal.SIGTERM,signal.SIG_IGN); time.sleep(600)'])
    lock = threading.Lock()

    def status():
        return {'service': 'wrong' if mode == 'wrong_service' else 'strata',
                'model': 'wrong' if mode == 'wrong_model' else models[0],
                'engine': 'wrong' if mode == 'wrong_engine' else 'SYNTHETIC-strata-engine-v1',
                'loaded': bool(loaded) and mode != 'health_only',
                'cache_max_tokens': contexts[models[0]], 'concurrency': {'serving': 1}}

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def reply(self, value, code=200):
            body = json.dumps(value).encode()
            self.send_response(code); self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body))); self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            if self.path == '/health':
                self.reply(status() if strata else {'status': 'ok'})
            elif self.path == '/v1/status' and strata:
                self.reply(status())
            elif self.path in ('/models', '/v1/models'):
                self.reply({'data': [{'id': m, 'status': {'value': 'loaded' if loaded == m else 'unloaded', 'failed': False}} for m in models]})
            elif self.path.startswith('/props'):
                self.reply({'model_alias': loaded, 'total_slots': 1, 'default_generation_settings': {'n_ctx': contexts.get(loaded, 4096)}})
            else:
                self.reply({'error': 'unsupported_synthetic_route'}, 404)

        def do_POST(self):
            nonlocal loaded
            n = int(self.headers.get('Content-Length', 0))
            if n > 1048576:
                self.reply({}, 413); return
            data = json.loads(self.rfile.read(n))
            model = data.get('model')
            if model not in models:
                self.reply({'error': 'exact_model_required'}, 400); return
            if self.path in ('/models/load', '/v1/load'):
                if mode == 'slow_load':
                    time.sleep(10)
                with lock:
                    loaded = model
                self.reply({'status': 'loaded', **status()} if strata else {'success': True})
            elif self.path in ('/models/unload', '/v1/unload'):
                if mode == 'unload_failure':
                    self.reply({}, 500); return
                with lock:
                    loaded = ''
                self.reply({'status': 'unloaded', **status()} if strata else {'success': True})
            elif self.path == '/v1/chat/completions':
                record({'stage': 'inference', 'request': data})
                if mode == 'slow_inference':
                    time.sleep(1)
                if not loaded and strata:  # real Strata can lazy-reload; must stop the tree
                    loaded = model
                if loaded != model:
                    self.reply({}, 409); return
                if data.get('stream'):
                    self.send_response(200); self.send_header('Content-Type', 'text/event-stream'); self.end_headers()
                    chunk = {'id': 'SYNTHETIC', 'model': 'wrong' if mode == 'wrong_inference' else model, 'choices': [{'index': 0, 'delta': {'content': 'SYNTHETIC'}, 'finish_reason': 'stop'}]}
                    self.wfile.write(('data: ' + json.dumps(chunk) + '\n\ndata: [DONE]\n\n').encode())
                    return
                self.reply({'id': 'SYNTHETIC', 'object': 'chat.completion',
                            'model': 'wrong' if mode == 'wrong_inference' else model,
                            'choices': [{'index': 0, 'message': {'role': 'assistant', 'content': 'SYNTHETIC red green blue'}, 'finish_reason': 'stop'}],
                            'usage': {'prompt_tokens': 16, 'completion_tokens': 4},
                            'timings': {'prompt_ms': 20, 'predicted_ms': 40, 'prompt_per_second': 800, 'predicted_per_second': 100}})
            else:
                self.reply({'error': 'unsupported_synthetic_route'}, 404)

    server = ThreadingHTTPServer(('127.0.0.1', int(flag('--port'))), Handler)
    def stop(*_):
        if mode == 'stubborn_tree':
            return
        threading.Thread(target=server.shutdown, daemon=True).start()
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    server.serve_forever(poll_interval=0.02)
    server.server_close()


if __name__ == '__main__':
    main()
