"""Verify a final Windows ZIP and run its template/API setup on same-source Linux.
Explicit Linux analogue, not PowerShell, Windows or GPU acceptance.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import socket
import struct
import subprocess
import time
import urllib.error
import urllib.request
import zipfile
from typing import Any


def digest(data):
    return hashlib.sha256(data).hexdigest()


def free_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1', 0))
        return s.getsockname()[1]


def gguf():
    data = bytearray(b'GGUF' + struct.pack('<IQQ', 3, 1, 1))
    def string(s):
        b = s.encode()
        data.extend(struct.pack('<Q', len(b)) + b)
    string('general.architecture')
    data.extend(struct.pack('<I', 8))
    string('llama')
    string('weight')
    data.extend(struct.pack('<IQIQ', 1, 1, 0, 0))
    data.extend(b'\0' * (-len(data) % 32))
    data.extend(struct.pack('<f', 1))
    return data


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--windows-zip', type=Path, required=True)
    p.add_argument('--linux-zip', type=Path, required=True)
    p.add_argument('--output', type=Path, required=True)
    a = p.parse_args()
    a.output.mkdir(parents=True, exist_ok=False)
    root = a.output / 'Selected Root With Spaces'
    root.mkdir()
    checks = []
    def passed(name, **facts):
        checks.append({'check': name, 'status': 'passed', **facts})
    with zipfile.ZipFile(a.windows_zip) as z:
        names = z.namelist()
        m = json.loads(z.read('manifest.json'))
        assert z.testzip() is None and len(names) == len(set(names))
        assert set(names) == set(m['files']) | {'manifest.json'}
        for name, h in m['files'].items():
            path = Path(name)
            assert not path.is_absolute() and '..' not in path.parts and ':' not in name and '\\' not in name
            assert digest(z.read(name)) == h
            assert path.suffix.lower() not in ('.db', '.gguf', '.log', '.dpapi')
            assert path.name != 'modeldock.yaml' and path.parts[0] not in ('state', 'logs', 'models', 'engines')
        assert z.read('modeldock.exe')[:2] == b'MZ'
        components = json.loads(z.read('provenance/components.json'))
        assert digest(z.read('modeldock.exe')) == components['manager_sha256']
        z.extractall(root)
    passed('Windows ZIP exact manifest/CRC/private-payload exclusion', members=len(names), provenance=components)
    ps = (root / 'Start-ModelDock.ps1').read_text()
    assert "Join-Path $PSScriptRoot 'modeldock.exe'" in ps
    assert "Join-Path $PSScriptRoot 'config\\modeldock.yaml'" in ps
    assert 'Push-Location -LiteralPath $PSScriptRoot' in ps and 'No fallback config is used.' in ps
    passed('Windows launcher fixed-root/missing-config guards', level='static only; PowerShell unavailable')
    with zipfile.ZipFile(a.linux_zip) as z:
        lm = json.loads(z.read('manifest.json'))
        executable_bytes = z.read('modeldock')
        assert digest(executable_bytes) == lm['files']['modeldock']
    exe = root / 'modeldock-linux-analogue'
    exe.write_bytes(executable_bytes)
    exe.chmod(0o755)
    outside = a.output / 'Different CWD'
    outside.mkdir()
    external = a.output / 'Approved External Models'
    external.mkdir()
    model = external / 'SYNTHETIC.gguf'
    model.write_bytes(gguf())
    config = root / 'config/modeldock.yaml'
    port = free_port()
    engine_port = None
    for candidate in range(8100, 8200):
        with socket.socket() as s:
            try:
                s.bind(('127.0.0.1', candidate))
                engine_port = candidate
                break
            except OSError:
                continue
    assert engine_port is not None, 'No unused instance port in template range'
    key = secrets.token_urlsafe(32)
    text = (root / 'config/modeldock.example.yaml').read_text()
    text = text.replace('management_keys: []', 'management_keys: ["' + key + '"]')
    text = text.replace('C:/APPROVED-ENGINE/llama-server.exe', str(exe))
    text = text.replace('C:/APPROVED-MODELS', str(external))
    text = text.replace('ACTUAL-ENGINE-IDENTITY', 'SYNTHETIC-no-engine-loaded')
    text = text.replace('port: 8080', 'port: ' + str(port))
    assert 'APPROVED-' not in text and 'ACTUAL-ENGINE-IDENTITY' not in text
    config.write_text(text)
    config.chmod(0o600)
    (root / 'config/.env').write_text('')
    env = {k: v for k, v in os.environ.items() if not k.startswith('LLAMACTL_')}
    env['LLAMACTL_CONFIG_PATH'] = str(config)
    env['HOME'] = str(a.output / 'isolated-home')
    env['XDG_CONFIG_HOME'] = str(a.output / 'isolated-config')
    base = 'http://127.0.0.1:' + str(port)
    events = []
    def call(method, path, body=None, want=200, authenticated=True) -> Any:
        req = urllib.request.Request(base + path, method=method,
            headers={'Content-Type': 'application/json', **({'Authorization': 'Bearer ' + key} if authenticated else {})},
            data=None if body is None else json.dumps(body).encode())
        try:
            with urllib.request.urlopen(req, timeout=20) as r:
                code, raw = r.status, r.read()
        except urllib.error.HTTPError as e:
            code, raw = e.code, e.read()
        events.append({'method': method, 'path': path, 'status': code})
        assert code == want, f'{method} {path} returned {code}, expected {want}: {raw.decode()[:1000]}'
        try:
            return json.loads(raw)
        except ValueError:
            return raw.decode()
    proc = None
    log = None
    def start():
        nonlocal proc, log
        # Same CWD/config contract as Start-ModelDock.ps1, NOT Windows script execution.
        log = (a.output / f'manager-{len(checks)}.log').open('wb')
        proc = subprocess.Popen([str(exe)], cwd=root, env=env, stdout=log, stderr=log)
        for _ in range(100):
            if proc.poll() is not None:
                raise RuntimeError('Linux analogue exited before HTTP readiness; inspect private-free log')
            try:
                urllib.request.urlopen(base + '/api', timeout=0.2).close()
                return
            except (OSError, urllib.error.URLError):
                time.sleep(0.1)
        raise RuntimeError('HTTP startup timeout')
    def stop():
        assert proc is not None and log is not None
        call('POST', '/api/v1/manager/shutdown', {'confirm': True}, 202)
        assert proc.wait(timeout=20) == 0
        log.close()
        with socket.socket() as s:
            assert s.connect_ex(('127.0.0.1', port)) != 0
    try:
        # Explicit missing config must reject even when another CWD has a valid config.
        (outside / 'config.yaml').write_text('data_dir: ./MUST-NOT-EXIST\n')
        missing_env = dict(env, LLAMACTL_CONFIG_PATH=str(root / 'config/absent.yaml'))
        refused = subprocess.run([str(exe)], cwd=outside, env=missing_env, capture_output=True, timeout=15)
        assert refused.returncode == 1 and b'refusing fallback' in refused.stderr
        assert not (outside / 'MUST-NOT-EXIST').exists() and not (root / 'state').exists()
        passed('Linux explicit missing config rejects without fallback/DB creation')
        # Caller starts from a different CWD, normal launcher contract changes to root.
        os.chdir(outside)
        start()
        call('GET', '/api/v1/manager', want=401, authenticated=False)
        call('GET', '/api/v1/manager')
        assert components['manager_source_commit'] in call('GET', '/api/v1/version')
        call('GET', '/api')
        call('GET', '/api/guide')
        call('GET', '/api/openapi.json')
        call('GET', '/api/engines/llama_cpp/parameters')
        assert '<html' in call('GET', '/').lower()
        options = {'controlled': True, 'environment_policy': 'isolated', 'backend_type': 'llama_cpp',
            'backend_options': {'port': engine_port, 'host': '127.0.0.1', 'no_models_autoload': True, 'models_max': 1},
            'control': {'engine': 'llama_cpp', 'models': {'initial': {'path': str(model)}}}}
        call('POST', '/api/v1/instances/local', options, 201)
        instance = call('GET', '/api/v1/instances/local')
        control = call('GET', '/api/v1/instances/local/control')
        # No engine was launched; independently verify exact test engine port is free.
        with socket.socket() as s:
            assert s.connect_ex(('127.0.0.1', engine_port)) != 0
        call('PUT', '/api/v1/instances/local/control', {'boot_id': control['boot_id'],
            'expected_revision': control['revision'], 'verified_stopped': True})
        inv = call('GET', '/api/v1/instances/local/inventory')
        scan = call('POST', '/api/v1/instances/local/inventory/scans', {'root_id': 'approved', 'filename': model.name})
        assert not scan['partial'] and scan.get('next') is None and len(scan['candidates']) == 1
        import uuid
        artifact = call('POST', '/api/v1/instances/local/inventory/verify', {'boot_id': inv['boot_id'],
            'expected_revision': inv['revision'], 'idempotency_key': str(uuid.uuid4()),
            'scan_id': scan['scan_id'], 'candidate_id': scan['candidates'][0]['candidate_id']})
        assert artifact['identity_level'] == 'verified' and artifact['file_state'] == 'complete'
        profile = call('POST', '/api/v1/instances/local/load-profiles', {'name': 'Portable saved profile',
            'engine': 'llama_cpp', 'artifact_id': artifact['artifact_id'],
            'artifact_manifest_digest': artifact['manifest_digest'], 'parameters': {'context': 4096}}, 201)
        pid = profile['profile_id']
        saved = call('GET', '/api/v1/load-profiles/' + pid)
        state_file = root / 'state/load-profiles' / (pid + '.json')
        config_sha, profile_sha = digest(config.read_bytes()), digest(state_file.read_bytes())
        assert (root / 'state/modeldock.db').is_file() and (root / 'state/logs').is_dir()
        assert not (outside / 'state').exists()
        passed('Linux clean first configuration from bundled template/API examples', authentication=True,
               inventory_verify=True, named_profile_saved=True, external_model_in_place=True, root_contains_spaces=True)
        if os.environ.get('PLAYWRIGHT_MODULE'):
            browser_env = dict(os.environ, PORTABLE_URL=base, PORTABLE_KEY=key,
                               PORTABLE_BROWSER_OUT=str(a.output / 'browser-before-restart.json'))
            browser = subprocess.run(['node', str(Path(__file__).with_name('verify_portable_browser.cjs'))],
                                     env=browser_env, capture_output=True, timeout=60)
            assert browser.returncode == 0, 'Browser check failed: ' + browser.stderr.decode()[:1000]
            passed('Linux actual Chrome normal login/docs/profile/UI exit', receipt='browser-before-restart.json')
            assert proc.wait(timeout=20) == 0
            log.close()
        else:
            stop()
        passed('Linux graceful exit', exit_code=proc.returncode)
        start()
        assert digest(config.read_bytes()) == config_sha and digest(state_file.read_bytes()) == profile_sha
        assert call('GET', '/api/v1/load-profiles/' + pid) == saved
        assert call('GET', '/api/v1/instances/local')['id'] == instance['id']
        call('GET', '/api/v1/manager')
        stop()
        passed('Linux same-root restart preserves configuration/DB/profile bytes and auth', exit_code=proc.returncode)
        assert key not in '\n'.join(p.read_text(errors='replace') for p in a.output.glob('*.log'))
        passed('No generated management secret in runtime evidence')
    finally:
        if proc and proc.poll() is None:
            proc.terminate()
            proc.wait(timeout=20)
        if log and not log.closed:
            log.close()
        # Keep the disposable configuration private; never include it in a deliverable.
        (a.output / 'http-statuses.json').write_text(json.dumps(events, indent=2))
        (a.output / 'verification.json').write_text(json.dumps({'checks': checks,
            'proof': 'Linux same-source analogue plus Windows static/archive checks; no Windows/PowerShell/GPU execution'}, indent=2))
    print(json.dumps({'result': 'passed', 'checks': len(checks), 'output': str(a.output)}))


if __name__ == '__main__':
    main()
