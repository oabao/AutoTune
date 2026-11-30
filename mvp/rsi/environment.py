"""环境指纹采集（对应文档《Benchmark & Evaluation》4 节 Environment Fingerprint）。

实验可比性首先依赖环境一致性。采集并固化实验环境指纹，
绑定到每次任务/实验，保证结果可复现、可追溯。
"""
import os
import platform
import uuid
from datetime import datetime, timezone


def collect_environment_fingerprint(program: str = None) -> dict:
    """采集当前执行环境的指纹（MVP 单机简化版）。"""
    return {
        "environment_id": "env_" + uuid.uuid4().hex[:16],
        "os": platform.system(),
        "os_version": platform.release(),
        "architecture": platform.machine(),
        "cpu_cores": os.cpu_count(),
        "python_version": platform.python_version(),
        "program": program,
        "collected_at": datetime.now(timezone.utc).isoformat(),
    }
