"""P2 增量 2：统计评价测试（对应文档《Benchmark & Evaluation》8~9 节）。

验证：改善率计算、Bootstrap 置信区间、以及「统计显著 + 实际意义」的结果分级
（CONFIRMED / LIKELY / INCONCLUSIVE / REGRESSION）。
"""
import unittest

from rsi.statistics import (
    improvement_ratio, bootstrap_improvement_ci, classify_improvement,
)


class TestStatistics(unittest.TestCase):
    def test_improvement_ratio_positive_for_real_improvement(self):
        base = [100, 102, 98, 101, 99]
        cand = [80, 82, 78, 81, 79]
        self.assertAlmostEqual(improvement_ratio(base, cand), 0.19, places=1)

    def test_bootstrap_ci_major_improvement_is_confirmed(self):
        base = [100, 102, 98, 101, 99, 100]
        cand = [70, 72, 68, 71, 69, 70]
        low, high = bootstrap_improvement_ci(base, cand)
        self.assertGreater(low, 0.02)  # 大幅改善，CI 下限应 > 实际阈值
        self.assertEqual(classify_improvement(0.3, low, high), "CONFIRMED")

    def test_noise_is_inconclusive(self):
        base = [100, 105, 95, 102, 98, 100]
        cand = [101, 98, 103, 97, 102, 99]
        low, high = bootstrap_improvement_ci(base, cand)
        self.assertLess(low, 0)  # 噪声：CI 下限 < 0
        self.assertEqual(classify_improvement(0.0, low, high), "INCONCLUSIVE")

    def test_regression_detected(self):
        base = [100, 102, 98]
        cand = [112, 110, 108]
        low, high = bootstrap_improvement_ci(base, cand)
        self.assertLess(high, 0)  # 恶化：CI 上限 < 0
        self.assertEqual(classify_improvement(-0.1, low, high), "REGRESSION")


if __name__ == "__main__":
    unittest.main()
