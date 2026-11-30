"""Evaluator：正确性 -> 硬约束 -> 性能 -> 统计 -> Pareto 评价。"""
from __future__ import annotations

from .models import Decision, Evaluation


class Evaluator:
    """独立于搜索的评价器，严格按顺序执行门禁。

    顺序：正确性（强制门禁） -> 硬约束 -> 性能对比 -> 统计置信度 -> Pareto 支配。
    """

    def __init__(self, adapter, goal, baseline_metrics: dict, reference: dict):
        self.adapter = adapter
        self.goal = goal
        self.baseline_metrics = baseline_metrics
        self.reference = reference
        self.objective_names = goal.objective_names()
        self.front = []
        self._seed_baseline()

    def _seed_baseline(self):
        self.front.append({"candidate_id": "baseline", "metrics": dict(self.baseline_metrics)})

    def evaluate(self, candidate_id: str, metrics: dict, experiment_status: str) -> Evaluation:
        # 实验基础设施失败：无法评价
        if experiment_status != "COMPLETED":
            return Evaluation(
                candidate_id=candidate_id,
                correctness_ok=False,
                constraint_ok=False,
                decision=Decision.REJECTED.value,
                summary="实验执行失败，无法评价",
            )

        c_ok, c_details = self.adapter.validate_correctness(metrics, self.reference)
        k_ok, k_details = self.goal.check_constraints(metrics)
        perf = self._improvements(metrics)
        confidence = self._confidence(perf)

        if not c_ok:
            pareto_status = "-"
            decision = Decision.INVALID.value
        elif not k_ok:
            pareto_status = "-"
            decision = Decision.INFEASIBLE.value
        else:
            pareto_status = self._update_front(candidate_id, metrics)
            decision = Decision.DOMINATED.value if pareto_status == "DOMINATED" else Decision.ACCEPTED.value

        summary = self._summary(c_ok, k_ok, pareto_status, decision, perf, confidence, c_details, k_details)
        return Evaluation(
            candidate_id=candidate_id,
            correctness_ok=c_ok,
            correctness_details=c_details,
            constraint_ok=k_ok,
            constraint_details=k_details,
            performance=perf,
            confidence=confidence,
            pareto_status=pareto_status,
            decision=decision,
            summary=summary,
        )

    def _improvements(self, metrics: dict) -> dict:
        """相对 baseline 计算每个 minimize 指标的改善率。"""
        perf = {}
        for obj in self.goal.objectives:
            name = obj["name"]
            base = float(self.baseline_metrics.get(name, 0.0))
            cand = float(metrics.get(name, 0.0))
            if obj.get("direction", "minimize") == "minimize":
                rate = (base - cand) / base if base else 0.0
            else:
                rate = (cand - base) / base if base else 0.0
            perf[name] = {"baseline": base, "candidate": cand, "improvement": rate}
        rates = [v["improvement"] for v in perf.values()]
        perf["_avg_improvement"] = sum(rates) / len(rates) if rates else 0.0
        return perf

    @staticmethod
    def _confidence(perf: dict) -> str:
        avg = perf.get("_avg_improvement", 0.0)
        if avg >= 0.05:
            return "CONFIRMED"
        if avg >= 0.02:
            return "LIKELY"
        if avg < 0:
            return "REGRESSION"
        return "NO_IMPROVEMENT"

    def _update_front(self, candidate_id: str, metrics: dict) -> str:
        """判断是否被当前 Pareto 前沿支配，并维护前沿。"""
        for f in self.front:
            if self._dominates(f["metrics"], metrics):
                return "DOMINATED"
        self.front = [f for f in self.front if not self._dominates(metrics, f["metrics"])]
        self.front.append({"candidate_id": candidate_id, "metrics": dict(metrics)})
        return "ON_FRONT"

    def _dominates(self, a: dict, b: dict) -> bool:
        """对 minimize 指标，A 支配 B 当且仅当 A 所有指标 <= B 且至少一个严格 <。"""
        at_least_one_strict = False
        for name in self.objective_names:
            av = float(a.get(name, 0.0))
            bv = float(b.get(name, 0.0))
            if av > bv + 1e-9:
                return False
            if av < bv - 1e-9:
                at_least_one_strict = True
        return at_least_one_strict

    @staticmethod
    def _summary(
        c_ok: bool,
        k_ok: bool,
        pareto_status: str,
        decision: str,
        perf: dict,
        confidence: str,
        c_details: list,
        k_details: list,
    ) -> str:
        parts = ["正确性%s" % ("通过" if c_ok else "失败")]
        if c_details:
            parts.append("（" + "；".join(c_details) + "）")
        if not c_ok:
            parts.append("，按正确性优先原则淘汰")
            return "".join(parts)
        parts.append("、硬约束%s" % ("通过" if k_ok else "失败"))
        if k_details:
            parts.append("（" + "；".join(k_details) + "）")
        if not k_ok:
            parts.append("，按硬约束优先原则判为不可行")
            return "".join(parts)
        avg = perf.get("_avg_improvement", 0.0)
        parts.append("、平均改善率 %.2f%%（%s）" % (avg * 100, confidence))
        parts.append("、Pareto 状态=%s" % pareto_status)
        return "".join(parts)
