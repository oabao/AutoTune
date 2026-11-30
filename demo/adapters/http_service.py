"""模拟 HTTP 服务 Adapter：声明参数 schema、正确性契约、目标与硬约束。"""
from __future__ import annotations

from typing import Optional

from .base import Adapter, CorrectnessContract, ParameterSchema


class HttpServiceAdapter(Adapter):
    name = "http_service"
    display_name = "模拟 HTTP 服务"

    def target_script(self) -> str:
        return "targets/http_service.py"

    def build_description(self) -> dict:
        return {
            "name": self.name,
            "display_name": self.display_name,
            "type": "service",
            "language": "python",
            "capabilities": ["parameter_tuning", "correctness_validation", "multi_objective", "constraint_check"],
            "parameters": [
                ParameterSchema(
                    name="worker_threads",
                    type="integer",
                    default=4,
                    description="并发工作线程数，影响吞吐与延迟",
                    min=1,
                    max=8,
                    restart_required=True,
                    risk="medium",
                ),
                ParameterSchema(
                    name="queue_size",
                    type="integer",
                    default=500,
                    description="请求队列容量，过小会排队溢出导致 error_rate>0",
                    min=10,
                    max=1000,
                    restart_required=True,
                    risk="high",
                ),
                ParameterSchema(
                    name="cache_size",
                    type="integer",
                    default=16,
                    description="缓存大小(MB)，影响峰值内存",
                    min=1,
                    max=32,
                    restart_required=True,
                    risk="medium",
                ),
            ],
            "correctness_contract": CorrectnessContract(checks=["error_rate_zero"]),
            "objectives": [
                {"name": "cpu_time_ms", "direction": "minimize", "label": "CPU 时间(ms)"},
                {"name": "peak_rss_kb", "direction": "minimize", "label": "峰值内存(KB)"},
            ],
            "constraints": [
                {"metric": "throughput", "op": ">=", "value": 8000.0, "label": "吞吐量 >= 8000 req/s"},
                {"metric": "p99_latency_ms", "op": "<=", "value": 30.0, "label": "P99 延迟 <= 30 ms"},
                {"metric": "error_rate", "op": "<=", "value": 0.0, "label": "错误率 <= 0"},
            ],
        }

    def validate_correctness(self, result: dict, expected: Optional[dict]) -> tuple:
        """正确性契约：error_rate 必须为 0（所有请求被正确处理）。"""
        metrics = result if isinstance(result, dict) else {}
        err = float(metrics.get("error_rate", 1.0))
        ok = err <= 1e-9
        if ok:
            detail = "错误率为 0，全部请求正确处理"
        else:
            detail = "错误率 %.4f > 0，存在被拒绝/溢出请求" % err
        return ok, [detail]

    def extract_metrics(self, result: dict) -> dict:
        m = result.get("metrics", {})
        return {
            "peak_rss_kb": int(m.get("peak_rss_kb", 0)),
            "throughput": float(m.get("throughput", 0.0)),
            "p99_latency_ms": float(m.get("p99_latency_ms", 0.0)),
            "error_rate": float(m.get("error_rate", 1.0)),
            "cpu_time": float(m.get("cpu_time", 0.0)),
        }
