"""RSI 引擎编排：接入 -> 基线 -> 搜索 -> 实验 -> 评价 -> Pareto -> 交付。"""
from __future__ import annotations

import threading

from adapters import create_adapter
from .candidate import CandidateManager
from .evaluator import Evaluator
from .experiment import ExperimentManager
from .goal import GoalManager
from .models import CandidateStatus, Decision, TaskStatus
from .search import SearchEngine
from .task import ActivityLog, TaskStateMachine


class EngineState:
    """全局共享状态，供 web/server.py 轮询读取（线程安全）。"""

    def __init__(self):
        self.lock = threading.Lock()
        self._log = ActivityLog()
        self.status = "IDLE"
        self.program = None
        self.programs = ["data_processor", "http_service"]
        self.task = None
        self.objectives = []
        self.constraints = []
        self.parameters = []
        self.budget = {}
        self.baseline = None
        self.candidates = []
        self.experiments = []
        self.evaluations = []
        self.pareto_front = []
        self.error = None
        self.summary = None

    def snapshot(self) -> dict:
        with self.lock:
            return {
                "status": self.status,
                "program": self.program,
                "programs": list(self.programs),
                "task": self.task,
                "objectives": list(self.objectives),
                "constraints": list(self.constraints),
                "parameters": list(self.parameters),
                "budget": dict(self.budget),
                "baseline": self.baseline,
                "candidates": list(self.candidates),
                "experiments": list(self.experiments),
                "evaluations": list(self.evaluations),
                "pareto_front": list(self.pareto_front),
                "activity_log": self._log.all(),
                "error": self.error,
                "summary": self.summary,
            }

    def reset_run(self):
        with self.lock:
            self._log = ActivityLog()
            self.task = None
            self.objectives = []
            self.constraints = []
            self.parameters = []
            self.budget = {}
            self.baseline = None
            self.candidates = []
            self.experiments = []
            self.evaluations = []
            self.pareto_front = []
            self.error = None
            self.summary = None

    def set_status(self, status: str):
        with self.lock:
            self.status = status

    def set_program(self, program: str):
        with self.lock:
            self.program = program

    def set_error(self, error: str):
        with self.lock:
            self.error = error

    def set_summary(self, summary):
        with self.lock:
            self.summary = summary

    def set_task(self, task: dict):
        with self.lock:
            self.task = task

    def set_objectives(self, objectives: list):
        with self.lock:
            self.objectives = list(objectives)

    def set_constraints(self, constraints: list):
        with self.lock:
            self.constraints = list(constraints)

    def set_parameters(self, parameters: list):
        with self.lock:
            self.parameters = list(parameters)

    def set_budget(self, budget: dict):
        with self.lock:
            self.budget = dict(budget)

    def set_baseline(self, baseline: dict):
        with self.lock:
            self.baseline = baseline

    def add_candidate(self, candidate: dict):
        with self.lock:
            self.candidates.append(candidate)

    def add_experiment(self, experiment: dict):
        with self.lock:
            self.experiments.append(experiment)

    def add_evaluation(self, evaluation: dict):
        with self.lock:
            self.evaluations.append(evaluation)

    def set_pareto_front(self, front: list):
        with self.lock:
            self.pareto_front = list(front)

    def add_log(self, agent: str, message: str):
        with self.lock:
            self._log.add(agent, message)


class Engine:
    """编排整个闭环，在后台线程运行。"""

    def __init__(
        self,
        project_root: str,
        max_experiments: int = 20,
        repetitions: int = 3,
        batch_size: int = 4,
        timeout_seconds: float = 120.0,
    ):
        self.project_root = project_root
        self.max_experiments = max_experiments
        self.repetitions = repetitions
        self.batch_size = batch_size
        self.timeout_seconds = timeout_seconds
        self.state = EngineState()
        self._thread = None
        self._stop = threading.Event()
        self._run_id = 0

    def start(self, program: str) -> dict:
        """启动/重启一次优化任务（可切换目标程序）。"""
        self._stop.set()
        if self._thread and self._thread.is_alive():
            self._thread.join(timeout=3.0)
        self._stop.clear()
        self._run_id += 1
        run_id = self._run_id
        self._thread = threading.Thread(target=self._run_loop, args=(program, run_id), daemon=True)
        self._thread.start()
        return {"ok": True, "program": program}

    def stop(self):
        self._stop.set()

    def _interrupted(self, run_id: int) -> bool:
        return self._stop.is_set() or run_id != self._run_id

    def _run_loop(self, program: str, run_id: int):
        state = self.state
        state.reset_run()
        state.set_program(program)
        state.set_status(TaskStatus.DISCOVERING.value)
        state.add_log("Planner", "接入目标程序「%s」，开始发现参数元数据与正确性契约..." % program)

        try:
            adapter = create_adapter(program, self.project_root)
            desc = adapter.discover()
        except Exception as exc:  # noqa: BLE001
            state.set_error("程序接入失败：%s" % exc)
            state.set_status("ERROR")
            return

        parameters_schema = list(desc["parameters"])
        objectives = list(desc["objectives"])
        constraints = list(desc["constraints"])
        budget = {"max_experiments": self.max_experiments, "repetitions": self.repetitions}
        goal = GoalManager(objectives, constraints, self.max_experiments, self.repetitions)

        state.set_task({
            "name": desc["display_name"],
            "type": desc.get("type", ""),
            "language": desc.get("language", ""),
            "capabilities": list(desc.get("capabilities", [])),
        })
        state.set_objectives(objectives)
        state.set_constraints(constraints)
        state.set_parameters([p.to_dict() for p in parameters_schema])
        state.set_budget(budget)

        state.add_log("Planner", "已发现程序「%s」：参数空间 %d 维，优化目标 %d 个，硬约束 %d 条。" % (
            desc["display_name"], len(parameters_schema), len(objectives), len(constraints)))

        default_config = {p.name: p.default for p in parameters_schema}
        tsm = TaskStateMachine()

        def advance(target: TaskStatus):
            # demo 中允许少量非严格顺序的迁移，仅做合法迁移登记，最终状态照常落库
            if tsm.can_transition(target):
                tsm.transition(target)
            state.set_status(target.value)

        # BASELINING
        advance(TaskStatus.BASELINING)
        state.add_log("Experiment", "使用默认配置建立基线（重复 %d 轮取中位数）..." % self.repetitions)
        exp_mgr = ExperimentManager(adapter, self.repetitions, timeout_seconds=self.timeout_seconds)
        baseline_exp = exp_mgr.run_baseline(default_config)
        if baseline_exp.status != "COMPLETED":
            state.set_error("基线执行失败：%s" % baseline_exp.error)
            state.set_status("ERROR")
            return
        baseline_metrics = dict(baseline_exp.metrics)
        reference = dict(baseline_metrics)
        state.set_baseline({
            "candidate_id": "baseline",
            "config": dict(default_config),
            "metrics": baseline_metrics,
        })
        state.add_experiment(baseline_exp.to_dict())

        # ANALYZING
        advance(TaskStatus.ANALYZING)
        checksum_note = ("，参考校验和=%s" % baseline_metrics.get("checksum", "N/A")) if "checksum" in baseline_metrics else ""
        state.add_log("Analyst", "已建立基线：CPU=%.1f ms，峰值内存=%d KB%s。" % (
            float(baseline_metrics.get("cpu_time_ms", 0.0)),
            int(baseline_metrics.get("peak_rss_kb", 0)),
            checksum_note,
        ))
        state.add_log("Analyst", "优化目标：%s；硬约束：%s。" % (
            "、".join(o["label"] for o in objectives),
            "；".join(c["label"] for c in constraints) if constraints else "无"))

        # PLANNING
        advance(TaskStatus.PLANNING)
        state.add_log("Planner", "制定优化计划：优先参数级优化，预算 %d 个实验，每候选重复 %d 轮，批大小 %d。" % (
            self.max_experiments, self.repetitions, self.batch_size))

        search = SearchEngine(parameters_schema)
        cand_mgr = CandidateManager()
        evaluator = Evaluator(adapter, goal, baseline_metrics, reference)

        state.add_log("Optimizer", "算法选择器：参数空间规模判定，选择算法=%s。" % search.algorithm)

        initial = search.sample_initial()
        state.add_log("Optimizer", "初始采样完成：默认配置 + 边界点 + Latin-Hypercube 风格随机，共 %d 个。" % len(initial))

        default_sig = cand_mgr.signature(default_config)
        pending_configs = [c for c in initial if cand_mgr.signature(c) != default_sig]

        all_history = []
        experiment_count = 0

        # OPTIMIZING
        advance(TaskStatus.OPTIMIZING)

        while experiment_count < self.max_experiments and pending_configs:
            if self._interrupted(run_id):
                state.add_log("Planner", "任务被中断，停止优化。")
                return

            # 生成本批候选
            batch = []
            carried = []
            for cfg in pending_configs:
                if len(batch) >= self.batch_size or experiment_count >= self.max_experiments:
                    carried.append(cfg)
                    continue
                if cand_mgr.signature(cfg) == default_sig:
                    continue
                cand = cand_mgr.create(cfg, parent_id="baseline", hypothesis=self._hypothesis(cfg, default_config))
                if cand is None:
                    continue
                batch.append(cand)
                experiment_count += 1
            pending_configs = carried

            if not batch:
                break

            for cand in batch:
                cand_mgr.set_status(cand.id, CandidateStatus.EXPERIMENTING.value)
                state.add_candidate(cand.to_dict())
                state.add_log("Optimizer", "生成候选 %s（%s）... %s" % (
                    cand.id, self._fmt_config(cand.config), cand.hypothesis))

            # EXPERIMENTING
            advance(TaskStatus.EXPERIMENTING)
            state.add_log("Experiment", "候选 %s 进入实验，重复 %d 轮与基线交错执行取中位数..." % (
                "、".join(c.id for c in batch), self.repetitions))

            experiments = exp_mgr.run_batch(batch, baseline_config=default_config)
            for exp in experiments:
                state.add_experiment(exp.to_dict())
                cand_mgr.set_status(exp.candidate_id, CandidateStatus.EVALUATED.value)

            # EVALUATING
            advance(TaskStatus.EVALUATING)
            for cand, exp in zip(batch, experiments):
                ev = evaluator.evaluate(cand.id, exp.metrics, exp.status)
                state.add_evaluation(ev.to_dict())
                if ev.decision in (Decision.ACCEPTED.value, Decision.DOMINATED.value):
                    cand_mgr.set_status(cand.id, CandidateStatus.ACCEPTED.value)
                else:
                    cand_mgr.set_status(cand.id, CandidateStatus.REJECTED.value)
                state.add_log("Evaluator", "候选 %s：%s" % (cand.id, ev.summary))
                all_history.append({
                    "config": dict(cand.config),
                    "pareto_status": ev.pareto_status,
                    "decision": ev.decision,
                    "metrics": dict(exp.metrics),
                })

            state.set_pareto_front(self._serialize_front(evaluator, cand_mgr, default_config))

            if experiment_count >= self.max_experiments:
                break

            # ITERATING
            advance(TaskStatus.ITERATING)
            next_cfgs = search.suggest_next(all_history, count=self.batch_size)
            next_cfgs = [
                c for c in next_cfgs
                if not cand_mgr.exists(c) and cand_mgr.signature(c) != default_sig
            ]
            pending_configs.extend(next_cfgs)
            state.add_log("Optimizer", "基于当前 Pareto 前沿局部扰动 + 随机探索，生成下一批 %d 个候选。" % len(next_cfgs))

            advance(TaskStatus.OPTIMIZING)

        # COMPLETED
        advance(TaskStatus.COMPLETED)
        state.set_pareto_front(self._serialize_front(evaluator, cand_mgr, default_config))
        state.set_summary(self._final_summary(state, evaluator, goal, cand_mgr))
        state.add_log("Evaluator", "优化完成：共执行 %d 个候选实验，Pareto 前沿保留 %d 个非支配点。" % (
            experiment_count, len(evaluator.front)))
        state.add_log("Planner", "任务闭环结束，结果已交付；可切换目标程序重新运行。")

    @staticmethod
    def _fmt_config(config: dict) -> str:
        return "，".join("%s=%s" % (k, v) for k, v in sorted(config.items()))

    @staticmethod
    def _hypothesis(config: dict, default: dict) -> str:
        diffs = ["%s=%s" % (k, v) for k, v in sorted(config.items()) if default.get(k) != v]
        if not diffs:
            return "沿用默认配置作为对照"
        return "调整 %s，预期在满足约束下降低目标指标" % "、".join(diffs)

    @staticmethod
    def _serialize_front(evaluator, cand_mgr, baseline_config: dict) -> list:
        front = []
        for f in evaluator.front:
            cid = f["candidate_id"]
            if cid == "baseline":
                config = dict(baseline_config)
                label = "baseline(默认)"
            else:
                cand = cand_mgr.get(cid)
                config = dict(cand.config) if cand else dict(f.get("config", {}))
                label = cid
            front.append({
                "candidate_id": cid,
                "label": label,
                "config": config,
                "metrics": dict(f["metrics"]),
            })
        key = evaluator.objective_names[0] if evaluator.objective_names else "cpu_time_ms"
        front.sort(key=lambda x: float(x["metrics"].get(key, 0.0)))
        return front

    @staticmethod
    def _final_summary(state, evaluator, goal, cand_mgr):
        baseline = state.baseline
        if not baseline:
            return None
        non_baseline = [f for f in evaluator.front if f["candidate_id"] != "baseline"]
        best = None
        best_avg = None
        for f in non_baseline:
            rates = []
            for obj in goal.objectives:
                name = obj["name"]
                b = float(baseline["metrics"].get(name, 0.0))
                c = float(f["metrics"].get(name, 0.0))
                if obj.get("direction", "minimize") == "minimize":
                    rates.append((b - c) / b if b else 0.0)
                else:
                    rates.append((c - b) / b if b else 0.0)
            avg = sum(rates) / len(rates) if rates else 0.0
            if best is None or avg > best_avg:
                best = f
                best_avg = avg
        comparison = []
        if best:
            bm = baseline["metrics"]
            cm = best["metrics"]
            for obj in goal.objectives:
                name = obj["name"]
                b = float(bm.get(name, 0.0))
                c = float(cm.get(name, 0.0))
                if obj.get("direction", "minimize") == "minimize":
                    rate = (b - c) / b if b else 0.0
                else:
                    rate = (c - b) / b if b else 0.0
                comparison.append({
                    "metric": obj["label"],
                    "baseline": round(b, 2),
                    "candidate": round(c, 2),
                    "improvement": round(rate, 4),
                })
            improved = [x for x in comparison if x["improvement"] > 1e-6]
            if improved:
                conclusion = "在满足正确性与硬约束前提下，最优 Pareto 候选 %s 相比基线：%s。" % (
                    best["candidate_id"],
                    "，".join("%s 改善 %.1f%%" % (x["metric"], x["improvement"] * 100) for x in improved))
            else:
                conclusion = "未找到在所有目标上优于基线的候选（Pareto 前沿仅含权衡解）。"
        else:
            conclusion = "未找到优于基线的可行候选（候选均被淘汰或被基线支配）。"
        best_cand = cand_mgr.get(best["candidate_id"]) if best else None
        return {
            "best_candidate_id": best["candidate_id"] if best else None,
            "best_config": best_cand.config if best_cand else None,
            "comparison": comparison,
            "conclusion": conclusion,
            "front_size": len(evaluator.front),
            "accepted_count": len(non_baseline),
        }
