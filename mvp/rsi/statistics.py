"""统计评价（对应文档《Benchmark & Evaluation》8~9 节）。

提供改善率计算、Bootstrap 置信区间，以及「统计显著 + 实际意义」结合的结果分级，
解决「1%~5% 的改善是否真实、是否值得部署」的判断问题。
"""
import random
import statistics as st


def improvement_ratio(baseline_samples: list, candidate_samples: list) -> float:
    """改善率 = (基线中位数 - 候选中位数) / 基线中位数（越小越好型指标）。"""
    base = st.median(baseline_samples)
    cand = st.median(candidate_samples)
    if base == 0:
        return 0.0
    return (base - cand) / base


def bootstrap_improvement_ci(baseline_samples: list, candidate_samples: list,
                             n_bootstrap: int = 1000, seed: int = 42):
    """Bootstrap 估计改善率的 95% 置信区间（文档 9.2）。

    MVP 简化为独立重采样；配对设计需按 pair 整体重采样（后续增强）。
    """
    rng = random.Random(seed)
    ratios = []
    for _ in range(n_bootstrap):
        b = [rng.choice(baseline_samples) for _ in baseline_samples]
        c = [rng.choice(candidate_samples) for _ in candidate_samples]
        ratios.append(improvement_ratio(b, c))
    ratios.sort()
    low = ratios[int(len(ratios) * 0.025)]
    high = ratios[int(len(ratios) * 0.975)]
    return low, high


def classify_improvement(improvement: float, ci_low: float, ci_high: float,
                         practical_threshold: float = 0.02) -> str:
    """结果分级（文档 9.5 统计结果等级）。

    - REGRESSION：CI 上限为负 → 显著恶化
    - CONFIRMED：CI 下限 > 实际阈值 → 统计充分且实际有意义
    - LIKELY：CI 下限 > 0 但未达实际阈值 → 有趋势但证据有限
    - INCONCLUSIVE：CI 跨越 0 → 无法判断
    """
    if ci_high < 0:
        return "REGRESSION"
    if ci_low > practical_threshold:
        return "CONFIRMED"
    if ci_low > 0:
        return "LIKELY"
    return "INCONCLUSIVE"
