"""P2 增量 1：环境指纹测试（对应文档《Benchmark & Evaluation》4 节）。

验证：能采集实验环境指纹，且稳定字段（OS/架构/核数）多次采集一致，
并能绑定到目标程序（保证结果可复现、可追溯）。
"""
import unittest

from rsi.environment import collect_environment_fingerprint


class TestEnvironmentFingerprint(unittest.TestCase):
    def test_collect_returns_key_fields(self):
        fp = collect_environment_fingerprint("transactions-agg")
        for key in ("os", "architecture", "cpu_cores", "python_version", "program"):
            self.assertIn(key, fp)
        self.assertTrue(fp["environment_id"].startswith("env_"))
        self.assertEqual(fp["program"], "transactions-agg")

    def test_stable_fields_consistent_across_calls(self):
        fp1 = collect_environment_fingerprint("p")
        fp2 = collect_environment_fingerprint("p")
        # 稳定字段在两次采集间一致（environment_id / collected_at 除外）
        self.assertEqual(fp1["os"], fp2["os"])
        self.assertEqual(fp1["architecture"], fp2["architecture"])
        self.assertEqual(fp1["cpu_cores"], fp2["cpu_cores"])


if __name__ == "__main__":
    unittest.main()
