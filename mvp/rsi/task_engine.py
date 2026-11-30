"""Task 驱动引擎（对应文档《核心数据模型》14 节时序 + 2.1 数据所有权）。

从 OptimizationTask 出发，解析关联的 Program → Adapter、Goal → 优化目标/约束，
绑定 Workload（测试集）与 CorrectnessContract（正确性契约），
组装成调优引擎可消费的上下文。体现「Control Plane 创建 Task → RSI Core 消费 Task」。
"""
from .adapter import ADAPTERS, BaseAdapter
from .domain import OptimizationGoal, OptimizationTask, Program
from .engine import OptimizationEngine


class TaskEngine:
    def __init__(self, repository, adapters: dict = None):
        self.repo = repository
        self.adapters = adapters or ADAPTERS

    def resolve_adapter(self, program: Program) -> BaseAdapter:
        """根据程序名从 Adapter 注册表解析适配器（文档 2.1：按能力而非硬编码选择）。"""
        cls = self.adapters.get(program.name)
        if not cls:
            raise ValueError(
                f"未找到程序 {program.name} 对应的 Adapter，可用: {list(self.adapters.keys())}")
        return cls()

    def build_objectives(self, goal: OptimizationGoal) -> list:
        """Goal.objective_schema → 引擎 objectives 列表。"""
        objectives = []
        for name in goal.objective_schema.get("minimize", []):
            objectives.append({"name": name, "direction": "minimize"})
        for name in goal.objective_schema.get("maximize", []):
            objectives.append({"name": name, "direction": "maximize"})
        return objectives

    def build_constraints(self, goal: OptimizationGoal) -> list:
        """Goal.constraint_schema → 引擎 constraints 列表。"""
        constraints = []
        for metric, spec in goal.constraint_schema.items():
            constraints.append({
                "metric": metric,
                "operator": spec["operator"],
                "value": spec["value"],
                "hard": spec.get("hard", True),
                "label": spec.get("label", f"{metric} {spec['operator']} {spec['value']}"),
            })
        return constraints

    def build_task_context(self, task: OptimizationTask) -> dict:
        """组装任务上下文：程序 + Adapter + 目标 + 约束 + 测试集 + 契约。"""
        program = self.repo.get_program(task.program_id)
        if not program:
            raise ValueError("程序不存在")
        goal = self.repo.get_goal(task.goal_id)
        workload = self.repo.get_workload(task.workload_id)
        contract = self.repo.get_contract(task.correctness_contract_id)
        if not (goal and workload and contract):
            raise ValueError("任务关联的目标/测试集/契约不完整")

        return {
            "task": task,
            "program": program,
            "adapter": self.resolve_adapter(program),
            "objectives": self.build_objectives(goal),
            "constraints": self.build_constraints(goal),
            "workload": workload,
            "contract": contract,
        }

    def run_task(self, task: OptimizationTask, max_experiments: int = 30,
                 repetitions: int = 3, seed: int = 42) -> dict:
        """从 Task 组装上下文并运行完整调优闭环（文档 14.1 时序）。"""
        ctx = self.build_task_context(task)
        engine = OptimizationEngine(
            adapter=ctx["adapter"],
            max_experiments=max_experiments,
            repetitions=repetitions,
            seed=seed,
            objectives=ctx["objectives"],
            constraints=ctx["constraints"],
        )
        return engine.run()
