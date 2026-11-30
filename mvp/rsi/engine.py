"""RSI 引擎：编排完整优化闭环，并维护可实时查询的状态。

闭环：discover → baseline → 初始采样 → 迭代(实验→评价→Pareto) → 汇总。
运行过程中不断更新 self.state（供 Web 工作台轮询），支持后台线程运行。
"""
import json
import threading
import time

from .adapter import GoAggregationAdapter
from .environment import collect_environment_fingerprint
from .evaluator import Evaluator
from .experiment import ExperimentRunner
from .search import SearchEngine
from .statistics import bootstrap_improvement_ci, classify_improvement, improvement_ratio


class OptimizationEngine:
    def __init__(self, adapter=None, max_experiments: int = 20,
                 repetitions: int = 3, seed: int = 42,
                 objectives: list = None, constraints: list = None):
        self.adapter = adapter or GoAggregationAdapter()
        self.max_experiments = max_experiments
        self.repetitions = repetitions
        self.seed = seed
        # 目标/约束可外部覆盖（Task 驱动时来自 Goal），默认取 Adapter 声明
        self.objectives = objectives or self.adapter.OBJECTIVES
        self.constraints = constraints if constraints is not None else self.adapter.CONSTRAINTS
        self.experiment = ExperimentRunner(self.adapter, repetitions)
        self.evaluator = Evaluator(self.objectives, self.constraints)
        self.log = []
        self.state = {}
        self._lock = threading.Lock()
        self._thread = None
        self._reset_state()

    # ---- 状态管理 ----
    def _reset_state(self):
        self.state = {
            "status": "CREATED",
            "program": {
                "name": self.adapter.name,
                "type": self.adapter.program_type,
                "language": self.adapter.language,
            },
            "environment": collect_environment_fingerprint(self.adapter.name),
            "objectives": self.objectives,
            "constraints": self.constraints,
            "parameters": [p.__dict__ for p in self.adapter.parameter_schema()],
            "budget": {"max_experiments": self.max_experiments,
                       "repetitions": self.repetitions},
            "baseline": None,
            "baseline_config": None,
            "reference_checksum": None,
            "candidates": [],
            "pareto_front": [],
            "best": None,
            "log": [],
            "summary": None,
            "progress": {"done": 0, "total": self.max_experiments},
            "current": None,
        }

    def get_state(self) -> dict:
        """返回状态快照（深拷贝，线程安全）。"""
        with self._lock:
            return json.loads(json.dumps(self.state))

    def _set(self, **kwargs):
        with self._lock:
            self.state.update(kwargs)

    def _log(self, msg: str):
        self.log.append({"ts": round(time.time() * 1000), "msg": msg})
        with self._lock:
            self.state["log"] = list(self.log)

    # ---- 主流程 ----
    def run(self) -> dict:
        self._reset_state()
        self._set(status="DISCOVERING")
        self._log("Planner：识别到 Go 程序 %s，进入参数级自动调优流程"
                  % self.adapter.name)

        # 1) Baseline
        self._set(status="BASELINING")
        self._log("Experiment：使用默认参数建立基线（重复 %d 轮取中位数）"
                  % self.repetitions)
        default_cfg = self.adapter.default_config()
        baseline_runs = self.experiment.run_candidate(default_cfg)
        baseline = self.experiment.median_of(baseline_runs)
        reference = baseline.checksum
        self._set(baseline=_metrics(baseline),
                  baseline_config=default_cfg,
                  reference_checksum=reference)
        self._log("Analyst：基线已建立，耗时 %.0f ms，峰值内存 %.0f MB"
                  % (baseline.elapsed_ms, baseline.peak_rss_kb / 1024))

        # 2) 搜索
        self._set(status="SEARCHING")
        search = SearchEngine(self.adapter.parameter_schema(), self.seed)
        batch = search.initial_batch(max(1, self.max_experiments // 2))
        self._log("Optimizer：生成初始候选 %d 个（默认+边界+随机）" % len(batch))

        # 3) 迭代实验 + 评价 + Pareto
        self._set(status="EXPERIMENTING")
        metrics_list = []          # [(candidate_id, metrics_dict)]
        exp_count = 0
        batch_idx = 0
        pareto_configs = []

        while exp_count < self.max_experiments and batch:
            batch_idx += 1
            self._log("Experiment：开始第 %d 批候选实验（%d 个）"
                      % (batch_idx, len(batch)))
            for cfg in batch:
                cid = "cnd_%04d" % (exp_count + 1)
                self._set(current={"id": cid, "config": cfg})
                self._log("Experiment：候选 %s 运行中，参数 %s"
                          % (cid, _fmt_cfg(cfg)))
                runs = self.experiment.run_candidate(cfg)
                median = self.experiment.median_of(runs)
                exp_count += 1

                ev = self.evaluator.evaluate(cid, median, baseline,
                                             self.adapter.is_correct(median, reference))
                if not ev.correctness_ok:
                    self._log("Evaluator：候选 %s 正确性失败，判 INVALID" % cid)
                    self._append_candidate(
                        _cand(cid, cfg, ev, median, "INVALID"), exp_count)
                    continue
                if ev.decision == "INFEASIBLE":
                    self._log("Evaluator：候选 %s 违反硬约束 %s，判 INFEASIBLE"
                              % (cid, _fmt_violations(ev.violations)))
                    self._append_candidate(
                        _cand(cid, cfg, ev, median, "INFEASIBLE"), exp_count)
                    continue

                m = _metrics(median)
                metrics_list.append((cid, m))
                front = self.evaluator.pareto_front(metrics_list)
                front_ids = {f[0] for f in front}
                decision = "ACCEPTED" if cid in front_ids else "DOMINATED"
                stats = self._statistical_eval(baseline_runs, runs)
                if decision == "ACCEPTED":
                    pareto_configs.append(cfg)
                    imp = ev.improvement
                    self._log("Evaluator：候选 %s 进入 Pareto 前沿，耗时改善 %.1f%%，内存改善 %.1f%%"
                              % (cid, imp["elapsed_ms"] * 100,
                                 imp["peak_rss_kb"] * 100))
                else:
                    self._log("Evaluator：候选 %s 被前沿支配，判 DOMINATED" % cid)
                self._append_candidate(
                    _cand(cid, cfg, ev, median, decision, stats), exp_count)
                self._set(pareto_front=_front_dicts(front))

            if exp_count >= self.max_experiments:
                break
            batch = search.next_batch(pareto_configs,
                                      self.max_experiments - exp_count)

        # 4) 汇总
        front = self.evaluator.pareto_front(metrics_list)
        best = self._best(self.state["candidates"])
        self._set(status="COMPLETED",
                  pareto_front=_front_dicts(front),
                  best=best,
                  summary=self._summary(best),
                  current=None,
                  progress={"done": exp_count, "total": self.max_experiments},
                  delivery=self.build_delivery(best))
        self._log("Planner：搜索完成，共 %d 次实验，Pareto 前沿 %d 个候选"
                  % (exp_count, len(front)))
        return self.get_state()

    def _append_candidate(self, cand, done):
        with self._lock:
            self.state["candidates"].append(cand)
            self.state["progress"]["done"] = done

    def run_async(self):
        """后台线程运行一次优化。"""
        if self._thread and self._thread.is_alive():
            return
        self._thread = threading.Thread(target=self.run, daemon=True)
        self._thread.start()
        return self._thread

    def is_running(self) -> bool:
        return bool(self._thread and self._thread.is_alive())

    # ---- 汇总 ----
    @staticmethod
    def _best(candidates):
        acc = [c for c in candidates if c["decision"] == "ACCEPTED"]
        if not acc:
            return None

        def score(c):
            imp = c.get("improvement", {})
            return imp.get("elapsed_ms", 0) + imp.get("peak_rss_kb", 0)
        return max(acc, key=score)

    def _summary(self, best):
        candidates = self.state["candidates"]
        n_invalid = sum(1 for c in candidates if c["decision"] == "INVALID")
        n_infeasible = sum(1 for c in candidates if c["decision"] == "INFEASIBLE")
        n_dominated = sum(1 for c in candidates if c["decision"] == "DOMINATED")
        n_accepted = sum(1 for c in candidates if c["decision"] == "ACCEPTED")
        summary = {
            "total_candidates": len(candidates),
            "accepted": n_accepted,
            "dominated": n_dominated,
            "invalid": n_invalid,
            "infeasible": n_infeasible,
        }
        if best:
            summary["best_id"] = best["id"]
            summary["best_elapsed_improve"] = best["improvement"].get("elapsed_ms", 0)
            summary["best_rss_improve"] = best["improvement"].get("peak_rss_kb", 0)
        return summary

    def _statistical_eval(self, baseline_runs, cand_runs) -> dict:
        """对每个优化目标计算改善率 + Bootstrap CI + 分级（文档 9 节）。"""
        stats = {}
        for obj in self.objectives:
            name = obj["name"]
            base_samples = [getattr(o, name) for o in baseline_runs]
            cand_samples = [getattr(o, name) for o in cand_runs]
            imp = improvement_ratio(base_samples, cand_samples)
            low, high = bootstrap_improvement_ci(base_samples, cand_samples)
            stats[name] = {
                "improvement": round(imp, 4),
                "ci": [round(low, 4), round(high, 4)],
                "grade": classify_improvement(imp, low, high),
            }
        return stats

    def build_delivery(self, best) -> dict:
        """构建交付物（对应文档《Control Plane》9.3 Delivery Manifest 协议）。

        参数优化场景的交付物 = 参数差异 + 验证结果 + 性能证据 + 回滚配置。
        """
        if not best:
            return None
        state = self.state
        baseline_cfg = state.get("baseline_config") or {}
        opt_cfg = best.get("config", {})

        # 参数差异（逐参数对比 baseline vs 最优候选）
        diff = []
        for k in sorted(opt_cfg.keys()):
            diff.append({
                "param": k,
                "baseline": baseline_cfg.get(k),
                "optimized": opt_cfg[k],
                "changed": baseline_cfg.get(k) != opt_cfg[k],
            })

        return {
            "delivery_id": "delivery-" + best["id"],
            "program": state["program"]["name"],
            "candidate_id": best["id"],
            "optimization_goal": state["objectives"],
            "constraints": state["constraints"],
            "parameter_diff": diff,
            "performance": {
                "baseline": state["baseline"],
                "optimized": best["metrics"],
                "improvement": best["improvement"],
            },
            "validation": {
                "correctness": "PASS" if best["correctness_ok"] else "FAIL",
                "constraints": "PASS",
            },
            "rollback": {"baseline_config": baseline_cfg},
            "reproducibility": {
                "budget": state["budget"],
                "candidate_id": best["id"],
                "reference_checksum": state.get("reference_checksum"),
            },
        }


def _fmt_cfg(cfg: dict) -> str:
    return ", ".join(f"{k}={v}" for k, v in sorted(cfg.items()))


def _metrics(o) -> dict:
    return {
        "elapsed_ms": round(o.elapsed_ms, 2),
        "peak_rss_kb": int(o.peak_rss_kb),
        "cpu_time": round(o.cpu_time, 4),
        "throughput": round(o.throughput, 1),
        "checksum": int(o.checksum),
        "error_rate": round(o.error_rate, 6),
        "p99_ms": round(o.p99_ms, 2),
    }


def _cand(cid, cfg, ev, median, decision, stats=None) -> dict:
    return {
        "id": cid,
        "config": cfg,
        "correctness_ok": ev.correctness_ok,
        "decision": decision,
        "improvement": {k: round(v, 4) for k, v in ev.improvement.items()},
        "metrics": _metrics(median),
        "violations": ev.violations,
        "statistics": stats,
    }


def _fmt_violations(violations) -> str:
    if not violations:
        return ""
    return "; ".join(f"{v['label']}（实际 {v['actual']}）" for v in violations)


def _front_dicts(front: list) -> list:
    return [{"id": cid, "metrics": m} for cid, m in front]
