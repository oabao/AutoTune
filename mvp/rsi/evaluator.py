"""Evaluator：独立评价器（正确性 → 硬约束 → 性能 → Pareto 支配）。

评价链严格按文档《RSICore》9.2 六步：正确性优先，其次硬约束（不满足判 INFEASIBLE），
再进行性能对比与 Pareto 支配判断。
"""
from .models import Evaluation, Observation


class Evaluator:
    def __init__(self, objectives: list, constraints: list = None):
        # objectives: [{"name": "elapsed_ms", "direction": "minimize"}, ...]
        # constraints: [{"metric", "operator", "value", "hard", "label"}, ...]
        self.objectives = objectives
        self.constraints = constraints or []

    def check_constraints(self, metrics: dict):
        """硬约束检查，返回 (是否满足, 违反详情列表)。"""
        violations = []
        for c in self.constraints:
            if not c.get("hard", True):
                continue
            actual = metrics.get(c["metric"])
            op = c["operator"]
            value = c["value"]
            bad = False
            if op == "LTE" and actual > value:
                bad = True
            elif op == "GTE" and actual < value:
                bad = True
            elif op == "EQ" and actual != value:
                bad = True
            if bad:
                violations.append({
                    "metric": c["metric"],
                    "operator": op,
                    "value": value,
                    "actual": actual,
                    "label": c.get("label", f"{c['metric']} {op} {value}"),
                })
        return (len(violations) == 0, violations)

    def improvement(self, cand: Observation, base: Observation) -> dict:
        """计算各 minimize 指标的改善率 (base - cand) / base。"""
        imp = {}
        for obj in self.objectives:
            name = obj["name"]
            b = getattr(base, name)
            c = getattr(cand, name)
            imp[name] = (b - c) / b if b else 0.0
        return imp

    def dominates(self, a: dict, b: dict) -> bool:
        """minimize 目标下，a 支配 b：仅对优化目标指标比较（全部 <= 且至少一个 <）。"""
        names = [obj["name"] for obj in self.objectives]
        all_le = all(a[n] <= b[n] for n in names)
        one_lt = any(a[n] < b[n] for n in names)
        return all_le and one_lt

    def pareto_front(self, metrics_list: list) -> list:
        """从 [(candidate_id, metrics_dict), ...] 中计算非支配前沿。"""
        front = []
        for cid, m in metrics_list:
            dominated = False
            for _, fm in front:
                if self.dominates(fm, m):
                    dominated = True
                    break
            if not dominated:
                # 移除被新点支配的前沿点
                front = [(fid, fm) for fid, fm in front
                         if not self.dominates(m, fm)]
                front.append((cid, m))
        return front

    def evaluate(self, candidate_id: str, median: Observation,
                 baseline: Observation, correct: bool) -> Evaluation:
        """生成候选评价：正确性优先（由 adapter 判定），其次硬约束，再计算改善率。"""
        # 1) 正确性门禁（失败 → INVALID，correct 由 adapter.is_correct 判定）
        if not correct:
            return Evaluation(candidate_id, False, "INVALID", {}, _obs_dict(median))

        metrics = _obs_dict(median)
        # 2) 硬约束门禁（违反 → INFEASIBLE）
        satisfied, violations = self.check_constraints(metrics)
        if not satisfied:
            return Evaluation(candidate_id, True, "INFEASIBLE", {}, metrics,
                              violations=violations)

        # 3) 性能对比（进入 Pareto 排序）
        return Evaluation(candidate_id, True, "ACCEPTED",
                          self.improvement(median, baseline), metrics)


def _obs_dict(o: Observation) -> dict:
    return {
        "elapsed_ms": o.elapsed_ms,
        "peak_rss_kb": o.peak_rss_kb,
        "cpu_time": o.cpu_time,
        "throughput": o.throughput,
        "checksum": o.checksum,
        "error_rate": o.error_rate,
        "p99_ms": o.p99_ms,
    }
