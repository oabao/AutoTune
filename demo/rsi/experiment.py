"""Experiment Manager + Worker：真实执行目标程序并采集指标。"""
from __future__ import annotations

import resource
import statistics
import time

from .models import Experiment


class ExperimentWorker:
    """单轮真实执行。

    CPU 采集：在 spawn 前记录一次 RUSAGE_CHILDREN，wait 后记录一次，
    差值即该候选的累计 CPU time（user+sys），单位为毫秒。
    """

    def __init__(self, adapter, timeout_seconds: float):
        self.adapter = adapter
        self.timeout_seconds = timeout_seconds

    def run_once(self, config: dict) -> dict:
        before = resource.getrusage(resource.RUSAGE_CHILDREN)
        raw = self.adapter.run(config, self.timeout_seconds)
        after = resource.getrusage(resource.RUSAGE_CHILDREN)
        cpu_delta = (after.ru_utime - before.ru_utime) + (after.ru_stime - before.ru_stime)

        run = {
            "ok": raw.get("ok", False),
            "error": raw.get("error", ""),
            "returncode": raw.get("returncode"),
        }
        extracted = self.adapter.extract_metrics(raw) if raw.get("ok") else {}
        run.update(extracted)
        # 权威指标覆盖目标程序自报值
        run["cpu_time_ms"] = cpu_delta * 1000.0
        run["elapsed_ms"] = float(raw.get("elapsed_ms", 0.0))
        run.setdefault("peak_rss_kb", 0)
        return run


class ExperimentManager:
    """批量实验 + 中位数聚合 + 基线/候选交错执行。"""

    def __init__(self, adapter, repetitions: int, timeout_seconds: float = 120.0):
        self.worker = ExperimentWorker(adapter, timeout_seconds)
        self.repetitions = repetitions
        self.timeout_seconds = timeout_seconds
        self._counter = 0

    def run_baseline(self, config: dict) -> Experiment:
        """默认配置跑 repetitions 轮，作为基线。"""
        runs = [self.worker.run_once(config) for _ in range(self.repetitions)]
        return self._make_experiment("baseline", config, runs)

    def run_batch(self, candidates: list, baseline_config: dict = None) -> list:
        """基线锚定 1 轮后，按轮次交错执行本批候选，降低时间漂移噪声。"""
        if baseline_config is not None:
            self.worker.run_once(baseline_config)
        collected = {c.id: [] for c in candidates}
        for _rep in range(self.repetitions):
            for cand in candidates:
                collected[cand.id].append(self.worker.run_once(cand.config))
        experiments = []
        for cand in candidates:
            experiments.append(self._make_experiment(cand.id, cand.config, collected[cand.id]))
        return experiments

    def _make_experiment(self, candidate_id: str, config: dict, runs: list) -> Experiment:
        self._counter += 1
        metrics = self._aggregate(runs)
        ok = all(r.get("ok") for r in runs)
        error = "；".join({r.get("error", "") for r in runs if r.get("error")})
        return Experiment(
            id="exp_%04d" % self._counter,
            candidate_id=candidate_id,
            config=dict(config),
            runs=runs,
            metrics=metrics,
            status="COMPLETED" if ok else "FAILED",
            error=error,
            started_at=time.strftime("%H:%M:%S"),
            finished_at=time.strftime("%H:%M:%S"),
        )

    @staticmethod
    def _aggregate(runs: list) -> dict:
        """多轮取中位数作为该候选代表值。"""
        agg = {}
        numeric_keys = set()
        for r in runs:
            for k, v in r.items():
                if isinstance(v, (int, float)) and not isinstance(v, bool):
                    numeric_keys.add(k)
        for k in numeric_keys:
            values = [
                r[k] for r in runs
                if k in r and isinstance(r[k], (int, float)) and not isinstance(r[k], bool)
            ]
            if values:
                agg[k] = statistics.median(values)
        for k in ("ok", "error", "returncode"):
            if runs:
                agg[k] = runs[0].get(k)
        return agg
