"""Synthetic release-guard tests; never use real host identifiers or credentials."""
import importlib.util
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / 'tools/check-public-content.py'
spec = importlib.util.spec_from_file_location('public_guard', SCRIPT)
assert spec is not None and spec.loader is not None
guard = importlib.util.module_from_spec(spec)
spec.loader.exec_module(guard)


class PublicGuardTests(unittest.TestCase):
    def test_good_examples_and_rejected_secrets(self):
        self.assertEqual(guard.check_bytes('docs/example.md', b'http://127.0.0.1:8080 api_key: "synthetic-backend-token"'), [])
        for data in [b'-----BEGIN ' + b'PRIVATE KEY-----', b'ghp_' + b'A' * 36,
                     b'https://' + b'user:long-password@invalid.example/',
                     b'api_key: "' + b'Z' * 32 + b'"']:
            self.assertTrue(guard.check_bytes('docs/example.md', data))

    def test_local_terms_in_binary_and_utf16(self):
        term = b'FICTIONAL-PRIVATE-HOST-9d24'
        for data in [b'MZ\0' + term, term.decode().encode('utf-16le')]:
            self.assertIn(('modeldock.exe', 'local-private-term'), guard.check_bytes('modeldock.exe', data, [term]))

    def test_zip_rejects_private_paths_and_embedded_term(self):
        with tempfile.TemporaryDirectory() as directory:
            archive = Path(directory) / 'candidate.zip'
            with zipfile.ZipFile(archive, 'w') as z:
                z.writestr('private/notes.md', 'local notes')
                z.writestr('modeldock.exe', b'MZ\0FICTIONAL-HOST-77')
            errors = guard.check_zip(archive, [b'FICTIONAL-HOST-77'])
            self.assertIn(('private/notes.md', 'private-runtime-path'), errors)
            self.assertIn(('modeldock.exe', 'local-private-term'), errors)

    def test_git_ignored_private_is_not_public_and_forced_add_rejects(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            subprocess.run(['git', 'init', '-q', str(root)], check=True)
            (root / '.gitignore').write_text('/private/\n')
            (root / 'README.md').write_text('public example')
            (root / 'private').mkdir()
            (root / 'private/notes.md').write_text('fictional private notes')
            self.assertEqual(guard.check_source(root), [])
            subprocess.run(['git', '-C', str(root), 'add', '-f', 'private/notes.md'], check=True)
            self.assertIn(('private/notes.md', 'private-runtime-path'), guard.check_source(root))

    def test_normal_assembler_refuses_tainted_manager_before_output(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            manager = root / 'modeldock.exe'
            manager.write_bytes(b'MZ\0FICTIONAL-PRIVATE-RELEASE-TERM')
            terms = root / 'local-terms.txt'
            terms.write_text('FICTIONAL-PRIVATE-RELEASE-TERM\n')
            out = root / 'not-created'
            env = dict(os.environ, MODELDOCK_PRIVATE_TERMS=str(terms))
            result = subprocess.run([sys.executable, str(ROOT / 'packaging/windows/build_release.py'),
                '--platform', 'windows-amd64', '--manager', str(manager), '--output', str(out),
                '--manager-source-commit', '0' * 40], env=env, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b'local-private-term', result.stdout)
            self.assertFalse(out.exists())


if __name__ == '__main__':
    unittest.main()
