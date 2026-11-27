"""Linux real-binary CLI regression (strace required); no engines or GPU.
Usage: python3 tools/verify-cli.py BINARY NEW_EVIDENCE_DIRECTORY
"""
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import time
import urllib.request

binary = Path(sys.argv[1]).resolve(strict=True)
root = Path(sys.argv[2]).resolve()
root.mkdir(parents=True, exist_ok=False)
env = {k: v for k, v in os.environ.items() if not k.startswith(('LLAMACTL_', 'LLAMA_'))}
results = []
for n, (args, expected) in enumerate([
    (['--help'], 0), (['-h'], 0), (['--version'], 0),
    (['--bogus'], 2), (['start'], 2),
    (['--help', '--bogus'], 2), (['--version', '--bogus'], 2),
    (['--help', '--version'], 2),
]):
    case = root / str(n)
    case.mkdir()
    cfg = case / 'must-not-read.yaml'
    cfg.write_text('invalid: [ yaml\n')
    trace = case / 'trace.txt'
    child_env = dict(env, HOME=str(case), XDG_DATA_HOME=str(case / 'xdg'),
                     LLAMACTL_CONFIG_PATH=str(cfg), LLAMACTL_DATA_DIRECTORY=str(case / 'data'))
    before = set(case.rglob('*'))
    p = subprocess.run(['strace', '-f', '-o', str(trace), '-e', 'trace=%file,%network,%process',
                        str(binary), *args], cwd=case, env=child_env, capture_output=True, text=True, timeout=10)
    assert p.returncode == expected, (args, p.returncode, p.stderr)
    text = trace.read_text()
    assert str(cfg) not in text, 'configuration read on early exit'
    assert 'bind(' not in text and 'listen(' not in text, 'listener on early exit'
    assert set(case.rglob('*')) - before == {trace}, 'unexpected filesystem creation'
    assert 'Read config' not in p.stderr and 'database' not in p.stderr.lower()
    (case / 'stdout.txt').write_text(p.stdout)
    (case / 'stderr.txt').write_text(p.stderr)
    results.append({'args': args, 'exit': p.returncode, 'config_read': False, 'data_created': False, 'listen': False})

case = root / 'normal-start'
case.mkdir()
with socket.socket() as s:
    s.bind(('127.0.0.1', 0))
    port = s.getsockname()[1]
state = case / 'state'
cfg = case / 'config.json'
cfg.write_text(json.dumps({'data_dir': str(state), 'server': {'host': '127.0.0.1', 'port': port},
    'database': {'path': str(state / 'synthetic.db')},
    'instances': {'instances_dir': str(state / 'instances'), 'logs_dir': str(state / 'logs'), 'auto_create_dirs': True},
    'backends': {'llama-cpp': {'command': str(case / 'must-not-spawn-engine'), 'args': [], 'cache_dir': str(case / 'cache')}},
    'auth': {'require_management_auth': True, 'management_keys': ['synthetic-cli-smoke-key']}}))
with (case / 'server.log').open('w') as log:
    p = subprocess.Popen([str(binary)], cwd=case, env=dict(env, HOME=str(case), LLAMACTL_CONFIG_PATH=str(cfg)), stdout=log, stderr=log)
    try:
        url = f'http://127.0.0.1:{port}/api/v1/version'
        deadline = time.monotonic() + 15
        while True:
            try:
                req = urllib.request.Request(url, headers={'Authorization': 'Bearer synthetic-cli-smoke-key'})
                with urllib.request.urlopen(req, timeout=1) as resp:
                    data = resp.read().decode('utf-8')
                    assert data.startswith('Version: '), data
                break
            except OSError:
                if p.poll() is not None or time.monotonic() > deadline:
                    raise
                time.sleep(.05)
        assert (state / 'synthetic.db').is_file(), 'normal path did not create SQLite'
        (case / 'version.json').write_text(json.dumps(data, indent=2))
    finally:
        if p.poll() is None:
            p.send_signal(signal.SIGTERM)
        code = p.wait(timeout=40)
assert code == 0, code
with socket.socket() as s:
    assert s.connect_ex(('127.0.0.1', port)) != 0, 'listener remains after exit'
results.append({'args': [], 'exit': code, 'authenticated_http': 200, 'sqlite_created': True, 'port_closed': True, 'pid': p.pid})
(root / 'results.json').write_text(json.dumps(results, indent=2))
print(json.dumps(results, indent=2))
