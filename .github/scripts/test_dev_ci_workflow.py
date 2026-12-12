import pathlib
import subprocess
import unittest
import yaml


REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
WORKFLOW_PATH = REPO_ROOT / '.github' / 'workflows' / 'dev-ci.yaml'
EXT_LOCKFILE_PATH = REPO_ROOT / 'apps' / 'extension' / 'package-lock.json'


class DevCiWorkflowTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.raw = WORKFLOW_PATH.read_text(encoding='utf-8')
        cls.doc = yaml.safe_load(cls.raw)
        # PyYAML 1.1 parses bare `on` key as boolean True.
        cls.triggers = cls.doc.get('on', cls.doc.get(True))
        cls.jobs = cls.doc['jobs']

    def test_triggers_preserve_pr_merge_group_and_workflow_call_without_path_filters(self):
        self.assertIsInstance(self.triggers, dict)
        self.assertIn('pull_request', self.triggers)
        self.assertIn('merge_group', self.triggers)
        self.assertIn('workflow_call', self.triggers)

        pr = self.triggers['pull_request']
        self.assertEqual(set(pr['branches']), {'dev', 'main'})
        self.assertNotIn('paths', pr)
        self.assertNotIn('paths-ignore', pr)

        mg = self.triggers['merge_group']
        self.assertEqual(set(mg['branches']), {'dev', 'main'})

    def test_existing_web_go_proto_jobs_preserved(self):
        for job_name in ('proto', 'web', 'auth', 'backend'):
            self.assertIn(job_name, self.jobs)

        proto_runs = '\n'.join(s.get('run', '') for s in self.jobs['proto']['steps'])
        self.assertIn('npm run proto:check', proto_runs)
        self.assertIn('npm run proto:breaking', proto_runs)

        web_runs = '\n'.join(s.get('run', '') for s in self.jobs['web']['steps'])
        self.assertIn('npm run typecheck', web_runs)
        self.assertIn('npm run lint:strict', web_runs)
        self.assertIn('bash scripts/test-screening-browser.sh', web_runs)

        auth_runs = '\n'.join(s.get('run', '') for s in self.jobs['auth']['steps'])
        self.assertIn('go test -race', auth_runs)

        backend_runs = '\n'.join(s.get('run', '') for s in self.jobs['backend']['steps'])
        self.assertIn('go test -race', backend_runs)

    def test_extension_job_uses_frozen_install_and_runs_checks_in_order(self):
        self.assertTrue(EXT_LOCKFILE_PATH.is_file(), 'apps/extension/package-lock.json must exist')
        ext = self.jobs['extension']
        self.assertNotIn('if', ext, 'extension job must not be conditionally skipped')

        steps = ext['steps']
        setup_node = [s for s in steps if s.get('uses', '').startswith('actions/setup-node@')]
        self.assertEqual(len(setup_node), 1)
        self.assertEqual(str(setup_node[0]['with']['node-version']), '22')
        self.assertEqual(setup_node[0]['with'].get('cache-dependency-path'), 'apps/extension/package-lock.json')

        # Ensure extension job never uploads artifacts (prevents leaking credentials/user data).
        uploads = [s for s in steps if s.get('uses', '').startswith('actions/upload-artifact@')]
        self.assertEqual(uploads, [])

        run_steps = [(i, s.get('working-directory'), s.get('run', '').strip()) for i, s in enumerate(steps) if 'run' in s]
        install_idx = next((i for i, wd, cmd in run_steps if wd == 'apps/extension' and cmd == 'npm ci'), None)
        typecheck_idx = next((i for i, _, cmd in run_steps if cmd == 'npm run ext:typecheck'), None)
        test_idx = next((i for i, _, cmd in run_steps if cmd == 'npm run ext:test'), None)
        build_idx = next((i for i, _, cmd in run_steps if cmd == 'npm run ext:build'), None)
        verify_idx = next((i for i, _, cmd in run_steps if 'apps/extension/dist/manifest.json' in cmd), None)

        self.assertIsNotNone(install_idx, 'extension job must run npm ci in apps/extension')
        self.assertIsNotNone(typecheck_idx, 'extension job must run npm run ext:typecheck')
        self.assertIsNotNone(test_idx, 'extension job must run npm run ext:test')
        self.assertIsNotNone(build_idx, 'extension job must run npm run ext:build')
        self.assertIsNotNone(verify_idx, 'extension job must verify generated dist artifacts')
        self.assertLess(install_idx, typecheck_idx)
        self.assertLess(typecheck_idx, test_idx)
        self.assertLess(test_idx, build_idx)
        self.assertLess(build_idx, verify_idx)

    def test_required_gate_enforces_extension_and_all_jobs(self):
        req = self.jobs['required']
        self.assertEqual(req['name'], 'Dev CI required')
        self.assertEqual(req['if'], 'always()')

        expected_needs = {'proto', 'web', 'extension', 'auth', 'backend'}
        self.assertEqual(set(req['needs']), expected_needs)
        for dep in req['needs']:
            self.assertIn(dep, self.jobs)

        step = req['steps'][0]
        env_map = step['env']
        for dep in expected_needs:
            self.assertIn(f'${{{{ needs.{dep}.result }}}}', env_map.values())

        gate_cmd = step['run']
        all_success = {k: 'success' for k in env_map}

        res = subprocess.run(['bash', '-c', gate_cmd], env=all_success, check=False)
        self.assertEqual(res.returncode, 0, 'required gate must pass when all jobs succeed')

        for bad_state in ('failure', 'cancelled', 'skipped', ''):
            env = dict(all_success)
            env['EXTENSION'] = bad_state
            res = subprocess.run(['bash', '-c', gate_cmd], env=env, check=False)
            self.assertNotEqual(
                res.returncode,
                0,
                f'required gate must fail when extension result is {bad_state!r}',
            )

        for key in ('PROTO', 'WEB', 'AUTH', 'BACKEND'):
            for bad_state in ('failure', 'cancelled'):
                env = dict(all_success)
                env[key] = bad_state
                res = subprocess.run(['bash', '-c', gate_cmd], env=env, check=False)
                self.assertNotEqual(
                    res.returncode,
                    0,
                    f'required gate must fail when {key} result is {bad_state!r}',
                )


if __name__ == '__main__':
    unittest.main()
