"""Adapter 抽象基类 + 参数/契约元数据。

Adapter 是「任意程序接入」的抽象：目标程序的参数合法范围、
正确性契约、优化目标与硬约束全部由 Adapter 声明的真实元数据提供，
搜索与采样不得凭空猜测。
"""
from __future__ import annotations

import json
import subprocess
import sys
import time
from abc import ABC, abstractmethod
from dataclasses import asdict, dataclass, field
from typing import Any, Optional


@dataclass
class ParameterSchema:
    """描述一个参数的元数据（真实来源）。"""

    name: str
    type: str  # integer / float / enum / boolean
    default: Any
    description: str
    min: Optional[Any] = None
    max: Optional[Any] = None
    choices: Optional[list] = None
    restart_required: bool = True
    risk: str = "low"

    def to_dict(self) -> dict:
        return asdict(self)


@dataclass
class CorrectnessContract:
    """描述正确性契约。"""

    checks: list = field(default_factory=list)

    def to_dict(self) -> dict:
        return {"checks": list(self.checks)}


class Adapter(ABC):
    """通用程序接入抽象基类。"""

    name: str = "base"
    display_name: str = "base"

    def __init__(self, project_root: str):
        self.project_root = project_root
        self._description: Optional[dict] = None

    def discover(self) -> dict:
        """返回程序描述（带缓存）。"""
        if self._description is None:
            self._description = self.build_description()
        return self._description

    @abstractmethod
    def build_description(self) -> dict:
        """构建程序描述：参数 schema、契约、目标、硬约束。"""

    @abstractmethod
    def target_script(self) -> str:
        """返回目标程序相对 project_root 的路径。"""

    def build_command(self, config: dict) -> list:
        """根据 config 构造命令行（参数名 -> --参数名）。"""
        desc = self.discover()
        cmd = [sys.executable, self.target_script()]
        for p in desc["parameters"]:
            flag = "--" + p.name
            value = config.get(p.name, p.default)
            if p.type == "boolean":
                if value:
                    cmd.append(flag)
            else:
                cmd.extend([flag, str(value)])
        return cmd

    def run(self, config: dict, timeout_seconds: float) -> dict:
        """真实 spawn 子进程执行目标程序，捕获 stdout 的 JSON 输出。

        注意：CPU 采集不在本方法完成（由 experiment.py 通过父进程
        RUSAGE_CHILDREN 差值采集），这里只负责真实执行与输出解析。
        """
        cmd = self.build_command(config)
        start = time.time()
        result = {
            "ok": False,
            "returncode": None,
            "stdout": "",
            "stderr": "",
            "elapsed_ms": 0.0,
            "metrics": {},
            "error": "",
        }
        try:
            proc = subprocess.Popen(
                cmd,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                cwd=self.project_root,
            )
            out, err = proc.communicate(timeout=timeout_seconds)
            result["elapsed_ms"] = (time.time() - start) * 1000.0
            result["returncode"] = proc.returncode
            result["stdout"] = out
            result["stderr"] = err
            if proc.returncode != 0:
                result["error"] = "目标程序退出码非 0：%s" % err.strip()[-500:]
                return result
            metrics = self._parse_stdout(out)
            if metrics is None:
                result["error"] = "无法解析目标程序 stdout 的 JSON：%s" % out.strip()[-200:]
                return result
            result["metrics"] = metrics
            result["ok"] = True
            return result
        except subprocess.TimeoutExpired:
            proc.kill()
            out, err = proc.communicate()
            result["elapsed_ms"] = (time.time() - start) * 1000.0
            result["stdout"] = out
            result["stderr"] = err
            result["error"] = "目标程序执行超时（>%.0fs）" % timeout_seconds
            return result
        except Exception as exc:  # noqa: BLE001
            result["error"] = "基础设施异常：%s" % exc
            return result

    @staticmethod
    def _parse_stdout(stdout: str) -> Optional[dict]:
        """目标程序保证 stdout 最后一行是单行 JSON。"""
        lines = [ln.strip() for ln in stdout.splitlines() if ln.strip()]
        if not lines:
            return None
        for line in reversed(lines):
            try:
                parsed = json.loads(line)
                if isinstance(parsed, dict):
                    return parsed
            except json.JSONDecodeError:
                continue
        return None

    def validate_correctness(self, result: dict, expected: Optional[dict]) -> tuple:
        """校验正确性。子类覆盖。返回 (是否通过, 明细列表)。"""
        return True, []

    def extract_metrics(self, result: dict) -> dict:
        """从 run 结果提取性能指标。默认直接取 stdout 解析结果。"""
        return dict(result.get("metrics", {}))
