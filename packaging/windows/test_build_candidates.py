"""Offline platform-selection tests; fake commands are NOT compilation evidence."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / 'tools/build-candidates.sh'


class BuildSelectionTests(unittest.TestCase):
    def test_platform_selection_preserves_legacy_and_windows_only(self):
        for platform, compiler, expected in [
            (None, False, ['linux']),
            (None, True, ['linux', 'windows']),
            ('all', True, ['linux', 'windows']),
            ('windows-amd64', True, ['windows']),
            ('linux-amd64', True, ['linux']),
        ]:
            with self.subTest(platform=platform, compiler=compiler), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                fake = root / 'commands'
                fake.mkdir()
                log = root / 'calls.jsonl'
                for name in ['npm', 'git', 'go']:
                    path = fake / name
                    path.write_text('#!' + sys.executable + '\n' + '''
import json, os, pathlib, sys
name = pathlib.Path(sys.argv[0]).name
with open(os.environ['SYNTHETIC_BUILD_LOG'], 'a') as stream:
    stream.write(json.dumps({'command': name, 'args': sys.argv[1:], 'os': os.environ.get('GOOS'), 'cc': os.environ.get('CC')}) + '\\n')
if name == 'git' and 'ls-files' not in sys.argv:
    print('SYNTHETIC-test-head-not-a-build')
if name == 'go':
    target = pathlib.Path(sys.argv[sys.argv.index('-o') + 1])
    target.write_text('SYNTHETIC selection test, not a manager binary')
''')
                    path.chmod(0o700)
                env = os.environ.copy()
                env.update(PATH=str(fake) + os.pathsep + env['PATH'], SYNTHETIC_BUILD_LOG=str(log), BUILD_TIME='SYNTHETIC-time')
                env.pop('WINDOWS_CC', None)
                if compiler:
                    env['WINDOWS_CC'] = '/synthetic/not-executed-compiler'
                out = root / 'output'
                command = ['bash', str(SCRIPT), str(out)]
                if platform:
                    command += ['--platform', platform]
                result = subprocess.run(command, env=env, text=True, capture_output=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                calls = [json.loads(line) for line in log.read_text().splitlines()]
                self.assertEqual([call['command'] for call in calls if call['command'] == 'npm'], ['npm', 'npm'])
                builds = [call for call in calls if call['command'] == 'go']
                self.assertEqual([call['os'] for call in builds], expected)
                self.assertEqual(len(list(out.iterdir())), len(expected))
                for call in builds:
                    self.assertIn('-trimpath', call['args'])
                    self.assertIn('main.version=0.1.0-integration-r4-portable2', call['args'][call['args'].index('-ldflags') + 1])

    def test_invalid_selection_fails_before_creating_output(self):
        for args in [[], ['--platform', 'unknown'], ['--platform', 'windows-amd64'], ['--wrong', 'all']]:
            with self.subTest(args=args), tempfile.TemporaryDirectory() as directory:
                out = Path(directory) / 'not-created'
                env = os.environ.copy()
                env.pop('WINDOWS_CC', None)
                command = ['bash', str(SCRIPT)] + ([str(out)] + args if args else [])
                result = subprocess.run(command, env=env, text=True, capture_output=True)
                self.assertEqual(result.returncode, 2)
                self.assertFalse(out.exists())


if __name__ == '__main__':
    unittest.main()
