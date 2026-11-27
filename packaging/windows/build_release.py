"""Assemble an engine-free ModelDock candidate; never install or download anything."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import zipfile


def public_guard(repo, *args):
    env = os.environ.copy()
    local_terms = repo / 'private/public-exclusions.txt'
    if not env.get('MODELDOCK_PRIVATE_TERMS') and local_terms.is_file():
        env['MODELDOCK_PRIVATE_TERMS'] = str(local_terms)
    subprocess.run(['python3', str(repo / 'tools/check-public-content.py'), *map(str, args)],
                   env=env, check=True)


GUIDE_TOPICS = ('discovery-save.md', 'query-version-restore.md', 'use-inference-release.md',
               'delete-local-files.md', 'windows-gpu.md', 'sampling-limits.md')


def dependency_notices(repo, manager, put):
    """Copy public license notices from the exact local build inputs, offline."""
    index = []

    def collect(kind, name, version, directory):
        files = sorted(p for p in directory.iterdir() if p.is_file() and
                       p.name.lower().startswith(('license', 'licence', 'copying', 'notice', 'copyright')))
        key = hashlib.sha256((kind + ':' + name + '@' + version).encode()).hexdigest()[:16]
        notices = []
        for file in files:
            if file.stat().st_size > 1048576:
                raise ValueError('dependency notice too large')
            target = 'licenses/dependencies/' + key + '/' + file.name
            put(target, file.read_bytes())
            notices.append(target)
        # Some npm packages publish only their declaration, not a LICENSE file.
        # Keep the original published metadata/README rather than invent a notice.
        if not notices and kind == 'npm':
            for filename in ('package.json', 'README.md'):
                file = directory / filename
                if file.is_file() and file.stat().st_size <= 1048576:
                    target = 'licenses/dependencies/' + key + '/' + filename
                    put(target, file.read_bytes())
                    notices.append(target)
        if not notices:
            raise ValueError('dependency notice missing: ' + name)
        if kind == 'npm' and name == 'react-remove-scroll-bar' and version == '2.3.8':
            target = 'licenses/react-remove-scroll-bar-MIT.txt'
            put(target, (repo / 'licenses/react-remove-scroll-bar-MIT.txt').read_bytes())
            notices.append(target)
        index.append({'ecosystem': kind, 'name': name, 'version': version, 'notices': notices})

    cache = Path(subprocess.check_output(['go', 'env', 'GOMODCACHE'], text=True).strip())
    goroot = Path(subprocess.check_output(['go', 'env', 'GOROOT'], text=True).strip())
    put('licenses/Go-LICENSE.txt', (goroot / 'LICENSE').read_bytes())
    info = subprocess.check_output(['go', 'version', '-m', str(manager)], text=True)
    for line in info.splitlines():
        parts = line.split()
        if parts and parts[0] == 'dep':
            name, version = parts[1:3]
            escaped = re.sub('[A-Z]', lambda m: '!' + m[0].lower(), name)
            collect('go', name, version, cache / (escaped + '@' + version))
    lock = json.loads((repo / 'webui/package-lock.json').read_text())
    for path, meta in sorted(lock['packages'].items()):
        if not path or meta.get('dev') or meta.get('devOptional'):
            continue
        directory = repo / 'webui' / path
        if not directory.is_dir():
            if meta.get('optional'):
                continue
            raise ValueError('required dependency not installed: ' + path)
        name = path.rsplit('node_modules/', 1)[-1]
        collect('npm', name, meta.get('version', 'unknown'), directory)
    put('licenses/dependencies.json', json.dumps(index, indent=2).encode())


def sha(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def validate_payload_name(name):
    p = PurePosixPath(name)
    if not name or not p.parts or p.is_absolute() or '..' in p.parts or ':' in name or '\\' in name:
        raise ValueError('unsafe payload path')
    if p.parts[0] in ('state', 'logs', 'daily', 'backups', 'engines', 'models') or p.name in ('.env', 'CC-REPORT.md', 'admin.dpapi') or p.suffix.lower() in ('.gguf', '.db', '.log', '.dpapi'):
        raise ValueError('private/runtime/engine/model data forbidden')


def reuse_notices(package, expected_sha, platform, manager, put):
    """Reuse exact-build notices offline, never import runtime/private payloads."""
    if not re.fullmatch('[0-9a-f]{64}', expected_sha) or sha(package) != expected_sha:
        raise ValueError('base package digest mismatch')
    with zipfile.ZipFile(package) as archive:
        names = archive.namelist()
        if len(names) != len(set(names)) or archive.testzip() is not None:
            raise ValueError('invalid base archive')
        manifest = json.loads(archive.read('manifest.json'))
        files = manifest['files']
        if set(names) != set(files) | {'manifest.json'}:
            raise ValueError('base manifest member mismatch')
        for name, digest in files.items():
            validate_payload_name(name)
            if hashlib.sha256(archive.read(name)).hexdigest() != digest:
                raise ValueError('base payload digest mismatch')
        components = json.loads(archive.read('provenance/components.json'))
        executable = 'modeldock.exe' if platform == 'windows-amd64' else 'modeldock'
        if (components['platform'] != platform or manifest['manager'] != executable or
                components['manager_sha256'] != sha(manager) or files[executable] != sha(manager)):
            raise ValueError('notice reuse requires identical manager/platform')
        for name in names:
            if name.startswith('licenses/'):
                put(name, archive.read(name))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--manager', required=True, type=Path)
    parser.add_argument('--platform', required=True, choices=['linux-amd64', 'windows-amd64'])
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--reuse-package', type=Path, help='Verified prior package; reuse notices only for identical manager bytes')
    parser.add_argument('--base-sha256', help='Independently recorded prior package SHA256')
    parser.add_argument('--manager-source-commit', required=True, help='Exact source commit of the prebuilt manager')
    args = parser.parse_args()
    if not re.fullmatch('[0-9a-f]{40}', args.manager_source_commit):
        parser.error('exact manager source commit required')
    if bool(args.reuse_package) != bool(args.base_sha256):
        parser.error('--reuse-package and --base-sha256 must be supplied together')
    if not args.manager.is_file():
        parser.error('prebuilt manager required')
    repo = Path(__file__).resolve().parents[2]
    public_guard(repo, '--source', repo, '--file', args.manager)
    args.output.mkdir(parents=True, exist_ok=False)

    def put(name, data):
        validate_payload_name(name)
        target = args.output / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(data)

    executable = 'modeldock.exe' if args.platform == 'windows-amd64' else 'modeldock'
    put(executable, args.manager.read_bytes())
    if args.platform == 'linux-amd64':
        (args.output / executable).chmod(0o755)
    for name in ('LICENSE', 'THIRD_PARTY_NOTICES.md', 'go.mod', 'go.sum'):
        put(name, (repo / name).read_bytes())
    put('README.md', (repo / 'packaging/windows/PACKAGE-README.md').read_bytes())
    put('SOURCE-README.md', (repo / 'README.md').read_bytes())
    put('packaging/windows/README.md', (repo / 'packaging/windows/README.md').read_bytes())
    put('AGENTS.md', (repo / 'packaging/windows/AGENTS.md').read_bytes())
    put('LOCAL-AGENT.zh-CN.md', (repo / 'packaging/windows/LOCAL-AGENT.zh-CN.md').read_bytes())
    if args.platform == 'windows-amd64':
        for name in ('Start-ModelDock.cmd', 'Start-ModelDock.ps1'):
            put(name, (repo / 'packaging/windows' / name).read_bytes())
        put('config/modeldock.example.yaml', (repo / 'packaging/windows/modeldock.example.yaml').read_bytes())
    for name in GUIDE_TOPICS:
        put('docs/guide/' + name, (repo / 'docs/guide' / name).read_bytes())
    put('docs/load-profiles-r4.zh-CN.md', (repo / 'docs/load-profiles-r4.zh-CN.md').read_bytes())
    for name in ('modeldock-engines.md', 'configuration.md', 'authentication.md', 'controlled-admission.md', 'control-api.zh-CN.md', 'control-openapi.yaml', 'resource-policy.md', 'resources.md', 'gguf-agent-tuning.zh-CN.md', 'evaluator-client.md', 'client-integration.zh-CN.md', 'backend-environment-and-presets.md', 'api-reference.md'):
        put('docs/' + name, (repo / 'docs' / name).read_bytes())
    for name in ('package.json', 'package-lock.json'):
        put('webui/' + name, (repo / 'webui' / name).read_bytes())
    put('tools/build-candidates.sh', (repo / 'tools/build-candidates.sh').read_bytes())
    put('tools/check-public-content.py', (repo / 'tools/check-public-content.py').read_bytes())
    if args.reuse_package:
        reuse_notices(args.reuse_package, args.base_sha256, args.platform, args.manager, put)
    else:
        dependency_notices(repo, args.manager, put)
    put('licenses/Strata-MIT.txt', (repo / 'tools/evaluator/strata_rules/LICENSE').read_bytes())
    # Explicit source allowlist: no repository sweep, config, credentials or evidence.
    for name in ('evaluator.py', 'tune.py', 'strata_adapter.py', 'README.md', 'tune-spec.example.json'):
        put('tools/evaluator/' + name, (repo / 'tools/evaluator' / name).read_bytes())
    for name in ('__init__.py', 'tune_knobs.py', 'user_args.py', 'LICENSE'):
        put('tools/evaluator/strata_rules/' + name, (repo / 'tools/evaluator/strata_rules' / name).read_bytes())
    package_commit = subprocess.check_output(['git', '-C', str(repo), 'rev-parse', 'HEAD'], text=True).strip()
    if subprocess.check_output(['git', '-C', str(repo), 'status', '--porcelain'], text=True).strip():
        raise ValueError('final package requires a clean committed source tree')
    put('provenance/components.json', json.dumps({'package_revision': 'r4-portable2', 'package_source_commit': package_commit, 'manager_source_commit': args.manager_source_commit, 'base_package_sha256': args.base_sha256, 'platform': args.platform, 'manager_sha256': sha(args.manager), 'engines_bundled': False, 'models_bundled': False, 'runtime_validation': 'not_asserted', 'upstream_contracts': {'llama.cpp': 'b1b770d90d94cad9e9ea5b993bdbc383a522fb28', 'Strata': '64524fb9fc82222ddce554c0643b64f056ec8366', 'llmfit': '26450cccaf3a3f14b1822875f2473847a744a718'}}, indent=2).encode())
    files = {p.relative_to(args.output).as_posix(): sha(p) for p in sorted(args.output.rglob('*')) if p.is_file()}
    put('manifest.json', json.dumps({'schema': 1, 'manager': executable, 'files': files}, indent=2).encode())
    target = Path(str(args.output) + '.zip')
    with zipfile.ZipFile(target, 'x', zipfile.ZIP_DEFLATED) as archive:
        for path in sorted(args.output.rglob('*')):
            if path.is_file():
                archive.write(path, path.relative_to(args.output).as_posix())
    with zipfile.ZipFile(target) as archive:
        if archive.testzip() is not None:
            raise ValueError('archive CRC failed')
        for name, digest in files.items():
            if hashlib.sha256(archive.read(name)).hexdigest() != digest:
                raise ValueError('archive content digest failed')
    public_guard(repo, '--zip', target)
    target.with_suffix('.zip.sha256').write_text(sha(target) + '  ' + target.name + '\n')
    print(json.dumps({'platform': args.platform, 'sha256': sha(target), 'payload_files': len(files) + 1}))


if __name__ == '__main__':
    main()
