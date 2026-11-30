"""数据处理程序 Adapter：声明参数 schema、正确性契约、目标与约束。"""
from __future__ import annotations

from typing import Optional

from .base import Adapter, CorrectnessContract, ParameterSchema


class DataProcessorAdapter(Adapter):
    name = "data_processor"
    display_name = "数据处理程序"

    def target_script(self) -> str:
        return "targets/data_processor.py"

    def build_description(self) -> dict:
        return {
            "name": self.name,
            "display_name": self.display_name,
            "type": "batch",
            "language": "python",
            "capabilities": ["parameter_tuning", "correctness_validation", "multi_objective"],
            "parameters": [
                ParameterSchema(
                    name="worker_threads",
                    type="integer",
                    default=4,
                    description="线程池并行度，线程过多会因上下文切换/GIL 争用增加 CPU 时间",
                    min=1,
                    max=8,
                    restart_required=True,
                    risk="medium",
                ),
                ParameterSchema(
                    name="batch_size",
                    type="integer",
                    default=1000,
                    description="处理批次粒度",
                    min=100,
                    max=5000,
                    restart_required=True,
                    risk="low",
                ),
                ParameterSchema(
                    name="buffer_size",
                    type="integer",
                    default=8,
                    description="缓冲区大小(MB)，影响峰值内存",
                    min=1,
                    max=16,
                    restart_required=True,
                    risk="medium",
                ),
            ],
            "correctness_contract": CorrectnessContract(checks=["checksum_matches"]),
            "objectives": [
                {"name": "cpu_time_ms", "direction": "minimize", "label": "CPU 时间(ms)"},
                {"name": "peak_rss_kb", "direction": "minimize", "label": "峰值内存(KB)"},
            ],
            "constraints": [],
        }

    def validate_correctness(self, result: dict, expected: Optional[dict]) -> tuple:
        """正确性：checksum 必须等于参考值（baseline 的确定性校验和）。"""
        metrics = result if isinstance(result, dict) else {}
        if expected is None:
            return True, ["无参考校验和，跳过"]
        ref = expected.get("checksum")
        got = metrics.get("checksum")
        if ref is None or got is None:
            return False, ["缺少校验和字段，无法校验"]
        ok = int(got) == int(ref)
        if ok:
            detail = "校验和一致（%d）" % int(got)
        else:
            detail = "校验和不一致：期望 %s 实际 %s" % (ref, got)
        return ok, [detail]

    def extract_metrics(self, result: dict) -> dict:
        m = result.get("metrics", {})
        return {
            "elapsed_ms": float(m.get("elapsed_ms", 0.0)),
            "peak_rss_kb": int(m.get("peak_rss_kb", 0)),
            "checksum": m.get("checksum"),
            "cpu_time_user": float(m.get("cpu_time_user", 0.0)),
            "cpu_time_sys": float(m.get("cpu_time_sys", 0.0)),
        }
