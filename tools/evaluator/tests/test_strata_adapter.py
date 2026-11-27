"""Pinned upstream deterministic rule projection; no model/runtime invocation."""
import unittest
import sys
import pathlib
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1]))
from strata_adapter import candidates, COMMIT, IDENTITY


class StrataRulesTest(unittest.TestCase):
    def facts(self):
        return dict(backend='cuda', family='qwen36', gpu_count=1, vram_mib=24576,
                    ram_gib=64, logical_threads=8, workers=2, hybrid_experts=True)

    def test_actual_upstream_rule_and_bounded_typed_projection(self):
        result = candidates({'context': 4096}, self.facts())
        self.assertEqual(COMMIT, '64524fb9fc82222ddce554c0643b64f056ec8366')
        self.assertTrue(IDENTITY.startswith('strata/v0.2.16/'))
        self.assertEqual(result['kind'], 'native_deterministic_rules_not_AI')
        self.assertEqual(result['input_proof'], 'declared_not_measured')
        self.assertLessEqual(len(result['candidates']), 8)
        arm = next(c for c in result['candidates'] if c['rule_id'] == 'q36_workers_explicit')
        self.assertEqual(arm['deployment'], {'context': 4096, 'pool_workers': 2})
        for c in result['candidates']:
            self.assertFalse(set(c['deployment']) - {'context', 'pool_workers', 'kv_resident', 'prefill', 'kv_grow'})
        self.assertTrue(result['skipped'])

    def test_unknown_or_unbounded_hardware_does_not_become_zero(self):
        for field in ('gpu_count', 'vram_mib', 'ram_gib', 'workers', 'logical_threads'):
            for value in (None, 0, -1, True, 2**40):
                facts = self.facts(); facts[field] = value
                with self.subTest(field=field, value=value), self.assertRaises(ValueError):
                    candidates({'context': 4096}, facts)
        facts = self.facts(); facts['command'] = 'forbidden'
        with self.assertRaises(ValueError): candidates({'context': 4096}, facts)


if __name__ == '__main__': unittest.main()
