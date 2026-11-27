"""Offline packaging invariants (development host only)."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

SCRIPT=Path(__file__).with_name('build_release.py')

class PackagingTests(unittest.TestCase):
    def test_private_files_never_enter_payload(self):
        self.assertTrue(SCRIPT.is_file(), 'release assembler is missing')
        spec=importlib.util.spec_from_file_location('build_release',SCRIPT)
        assert spec is not None and spec.loader is not None
        module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
        for name in ['', '.', '../escape', '/absolute', 'C:\\private', '.env','admin.dpapi','state/daily/llamactl.db','logs/private.log','model.gguf','CC-REPORT.md','daily/config.json','engines/engine.dll','models/weights.bin']:
            with self.subTest(name=name):
                with self.assertRaises(ValueError):module.validate_payload_name(name)
        module.validate_payload_name('templates/config.example.json')
        module.validate_payload_name('licenses/Strata-MIT.txt')

    def test_r4_fixed_foreground_launcher_and_empty_secret_template(self):
        directory = SCRIPT.parent
        ps = (directory / 'Start-ModelDock.ps1').read_text()
        self.assertIn("Join-Path $PSScriptRoot 'modeldock.exe'", ps)
        self.assertIn("Join-Path $PSScriptRoot 'config\\modeldock.yaml'", ps)
        self.assertIn('Push-Location -LiteralPath $PSScriptRoot', ps)
        self.assertIn('$env:LLAMACTL_CONFIG_PATH = $Config', ps)
        self.assertNotIn('Start-Process', ps)
        self.assertNotIn('Restart-Service', ps)
        template = (directory / 'modeldock.example.yaml').read_text()
        self.assertIn('admin_pin: ""', template)
        self.assertIn('management_keys: []', template)
        self.assertIn('device_uuids: []', template)
        self.assertIn("put('config/modeldock.example.yaml'", SCRIPT.read_text())
        self.assertIn("'Start-ModelDock.cmd', 'Start-ModelDock.ps1'", SCRIPT.read_text())

    def test_topic_docs_are_explicit_public_payloads(self):
        spec = importlib.util.spec_from_file_location('build_release', SCRIPT)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        directory = SCRIPT.parents[2] / 'docs/guide'
        self.assertEqual(set(module.GUIDE_TOPICS), {p.name for p in directory.glob('*.md')})
        for name in module.GUIDE_TOPICS:
            module.validate_payload_name('docs/guide/' + name)
            text = (directory / name).read_text()
            self.assertTrue(text.startswith('# '))
            self.assertIn('```', text)
        self.assertIn("put('docs/guide/' + name", SCRIPT.read_text())

    def test_public_notices_preserve_names_without_local_paths(self):
        spec = importlib.util.spec_from_file_location('build_release', SCRIPT)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            cache = root / 'cache'
            dependency = cache / 'example.test/!foo@v1.0.0'
            dependency.mkdir(parents=True)
            (dependency / 'LICENSE').write_text('SYNTHETIC test notice')
            goroot = root / 'goroot'
            goroot.mkdir()
            (goroot / 'LICENSE').write_text('SYNTHETIC Go notice')
            ui = root / 'webui/node_modules/synthetic-package'
            ui.mkdir(parents=True)
            (ui / 'package.json').write_text('{"name":"synthetic-package","license":"MIT"}')
            (root / 'webui/package-lock.json').write_text(json.dumps({'packages': {
                'node_modules/synthetic-package': {'version': '1.0.0'},
            }}))
            def output(argv, **kwargs):
                if argv == ['go', 'env', 'GOMODCACHE']:
                    return str(cache)
                if argv == ['go', 'env', 'GOROOT']:
                    return str(goroot)
                return '\tdep\texample.test/Foo\tv1.0.0\th1:synthetic\n'
            payload = {}
            with patch.object(module.subprocess, 'check_output', side_effect=output):
                module.dependency_notices(root, Path('synthetic-manager'), payload.__setitem__)
            index = json.loads(payload['licenses/dependencies.json'])
            self.assertEqual([item['name'] for item in index], ['example.test/Foo', 'synthetic-package'])
            self.assertNotIn(str(root), json.dumps(index))
            for item in index:
                self.assertTrue(all(name in payload for name in item['notices']))

    def test_portable_setup_and_notice_reuse(self):
        import hashlib
        import zipfile
        spec = importlib.util.spec_from_file_location('build_release', SCRIPT)
        assert spec is not None and spec.loader is not None
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        guide = (SCRIPT.parent / 'LOCAL-AGENT.zh-CN.md').read_text()
        for marker in ('management_keys: []', 'n1:', 'engine_identity:', 'roots:', 'administrator_read_only_placement: false'):
            self.assertIn(marker, (SCRIPT.parent / 'modeldock.example.yaml').read_text())
        for marker in ('/inventory/scans', '/inventory/verify', '/load-profiles', 'Start-ModelDock.cmd', 'UTF8Encoding($false)', 'config\\.env'):
            self.assertIn(marker, guide)
        self.assertIn('port=8102', guide)
        self.assertNotIn('port=18102', guide)
        self.assertIn('LOCAL-AGENT.zh-CN.md', SCRIPT.read_text())
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            manager = root / 'manager'
            manager.write_bytes(b'SYNTHETIC manager')
            executable = 'modeldock.exe'
            files = {executable: manager.read_bytes(), 'licenses/Go-LICENSE.txt': b'SYNTHETIC notice',
                     'provenance/components.json': json.dumps({'platform': 'windows-amd64',
                         'manager_sha256': module.sha(manager)}).encode()}
            manifest = {'manager': executable, 'files': {n: hashlib.sha256(b).hexdigest() for n, b in files.items()}}
            archive = root / 'base.zip'
            with zipfile.ZipFile(archive, 'w') as z:
                for n, b in files.items(): z.writestr(n, b)
                z.writestr('manifest.json', json.dumps(manifest))
            payload = {}
            module.reuse_notices(archive, module.sha(archive), 'windows-amd64', manager, payload.__setitem__)
            self.assertEqual(payload, {'licenses/Go-LICENSE.txt': b'SYNTHETIC notice'})
            with self.assertRaises(ValueError):
                module.reuse_notices(archive, '0' * 64, 'windows-amd64', manager, payload.__setitem__)
            manager.write_bytes(b'different manager')
            with self.assertRaises(ValueError):
                module.reuse_notices(archive, module.sha(archive), 'windows-amd64', manager, payload.__setitem__)

if __name__=='__main__':unittest.main()
