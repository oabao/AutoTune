"""Goal Manager：结构化保存优化目标、硬约束与预算。"""
from __future__ import annotations

from typing import Any


class GoalManager:
    """把目标程序的优化目标、硬约束、预算统一结构化。"""

    def __init__(
        self,
        objectives: list,
        constraints: list,
        max_experiments: int,
        repetitions: int,
    ):
        self.objectives = list(objectives)
        self.constraints = list(constraints)
        self.max_experiments = int(max_experiments)
        self.repetitions = int(repetitions)

    def objective_names(self) -> list:
        """返回所有优化目标指标名（均为 minimize/maximize 的数值指标）。"""
        return [o["name"] for o in self.objectives]

    def check_constraints(self, metrics: dict) -> tuple:
        """硬约束检查：任一不满足即判不可行。

        返回 (是否全部满足, 明细列表)。
        """
        details = []
        ok = True
        for c in self.constraints:
            metric = c["metric"]
            op = c["op"]
            value = c["value"]
            actual = metrics.get(metric)
            if actual is None:
                ok = False
                details.append("%s：缺少指标 %s" % (c["label"], metric))
                continue
            satisfied = self._apply_op(float(actual), op, float(value))
            if not satisfied:
                ok = False
            details.append(
                "%s：实际 %.4f %s %.4f -> %s"
                % (c["label"], float(actual), op, float(value), "通过" if satisfied else "不通过")
            )
        return ok, details

    @staticmethod
    def _apply_op(a: float, op: str, b: float) -> bool:
        if op == ">=":
            return a >= b
        if op == "<=":
            return a <= b
        if op == ">":
            return a > b
        if op == "<":
            return a < b
        if op == "==":
            return abs(a - b) < 1e-9
        return False

    def to_dict(self) -> dict:
        return {
            "objectives": self.objectives,
            "constraints": self.constraints,
            "max_experiments": self.max_experiments,
            "repetitions": self.repetitions,
        }
