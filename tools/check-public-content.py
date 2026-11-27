#!/usr/bin/env python3
"""Lightweight release guard, not a guarantee of exhaustive privacy detection.

Checks tracked + nonignored source, ZIP members, or explicit binary files. Optional
local literal terms are supplied with --deny-file or MODELDOCK_PRIVATE_TERMS.
Diagnostics contain rule/path only, never the matching secret or private term.
"""
import argparse
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import zipfile

SOURCE_ROOTS = {'cmd', 'docs', 'examples', 'packaging', 'pkg', 'tools', 'webui', 'licenses'}
SOURCE_FILES = {'.dockerignore', '.gitignore', 'LICENSE', 'README.md', 'THIRD_PARTY_NOTICES.md', 'go.mod', 'go.sum'}
PATTERNS = {
    'private-key': rb'-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----',
    'provider-token': rb'(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,}|AKIA[A-Z0-9]{16}|sk-proj-[A-Za-z0-9_-]{30,})',
    'credential-url': rb'https?://[^\s/:@]+:[^\s/@]+@',
    # Public Swagger UI dependency source maps retain this upstream CI path.
    # This exact third-party prefix is not a local operator home directory.
    'personal-home': rb'(?:/home/(?!ubuntu/workspace/oss-swagger-ui-release/)|/Users/)[A-Za-z0-9_.-]+/',
    'internal-card': rb'\bt_[0-9a-f]{8}\b',
}


def forbidden_path(name):
    p = PurePosixPath(name)
    return (not p.parts or p.is_absolute() or '..' in p.parts or ':' in name or '\\' in name
            or any(x.lower() in {'private', '.git'} for x in p.parts)
            or p.parts[0].lower() in {'state', 'logs', 'daily', 'backups', 'engines', 'models'}
            or p.name.lower() in {'.env', 'admin.dpapi', 'modeldock.yaml', 'config.yaml', 'acceptance.json', 'management-key', 'cc-report.md'}
            or p.suffix.lower() in {'.db', '.sqlite', '.sqlite3', '.log', '.dpapi', '.gguf', '.pem', '.key'})


def load_terms(path):
    if not path:
        return []
    return [line.encode() for line in Path(path).read_text().splitlines() if line and not line.startswith('#')]


def check_bytes(name, data, terms=()):
    errors = []
    if forbidden_path(name):
        errors.append((name, 'private-runtime-path'))
    for rule, pattern in PATTERNS.items():
        if re.search(pattern, data):
            errors.append((name, rule))
    literals = re.findall(rb'''(?i)(?:api[_-]?key|client[_-]?secret|access[_-]?token|password)\s*["']?\s*[:=]\s*["']([A-Za-z0-9_+/=.$!@%-]{20,})["']''', data)
    for value in literals:
        if not any(marker in value.lower() for marker in (b'synthetic', b'test', b'example', b'your-', b'placeholder', b'fake', b'${', b'$env:', b'$managementkey')):
            errors.append((name, 'credential-literal'))
            break
    for term in terms:
        if term in data or term.decode().encode('utf-16le') in data:
            errors.append((name, 'local-private-term'))
            break
    return errors


def check_source(root, terms=()):
    names = subprocess.check_output(['git', '-C', str(root), 'ls-files', '-z', '--cached', '--others', '--exclude-standard']).split(b'\0')
    errors = []
    for raw in sorted(set(names)):
        if not raw:
            continue
        name = os.fsdecode(raw)
        path = root / name
        if not path.is_file():
            continue  # tracked deletion; not part of the proposed tree
        if name not in SOURCE_FILES and PurePosixPath(name).parts[0] not in SOURCE_ROOTS:
            errors.append((name, 'source-not-allowlisted'))
        if path.is_symlink():
            errors.append((name, 'source-symlink'))
        errors += check_bytes(name, path.read_bytes(), terms)
    return errors


def check_zip(path, terms=()):
    errors = []
    with zipfile.ZipFile(path) as archive:
        names = archive.namelist()
        if len(names) != len(set(names)) or archive.testzip() is not None:
            errors.append((path.name, 'zip-integrity'))
        for name in names:
            if not name.endswith('/'):
                errors += check_bytes(name, archive.read(name), terms)
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--source', type=Path)
    parser.add_argument('--zip', action='append', type=Path, default=[])
    parser.add_argument('--file', action='append', type=Path, default=[])
    parser.add_argument('--deny-file', default=os.environ.get('MODELDOCK_PRIVATE_TERMS'))
    args = parser.parse_args()
    if not (args.source or args.zip or args.file):
        parser.error('select source, ZIP or file')
    terms = load_terms(args.deny_file)
    errors = check_source(args.source, terms) if args.source else []
    for path in args.zip:
        errors += check_zip(path, terms)
    for path in args.file:
        errors += check_bytes(path.name, path.read_bytes(), terms)
    for name, rule in errors:
        print(f'REJECT {name}: {rule}')
    if errors:
        raise SystemExit(1)
    print('Public-content guard passed (heuristic; local terms checked when supplied).')


if __name__ == '__main__':
    main()
