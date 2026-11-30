"""RSI MVP 核心数据模型。"""
from dataclasses import dataclass, field, asdict
from typing import Optional


@dataclass
class Parameter:
    """可调参数元数据（采样范围必须来自这里，不凭空猜测）。"""
    name: str
    type: str                 # "integer" | "enum"
    default: int
    min: Optional[int] = None
    max: Optional[int] = None
    choices: Optional[list] = None
    description: str = ""


@dataclass
class Candidate:
    """一个参数组合候选。"""
    id: str
    config: dict
    parent_id: Optional[str] = None
    hypothesis: str = ""
    status: str = "GENERATED"


@dataclass
class Observation:
    """一次实验观测（一次真实运行目标程序的指标）。"""
    elapsed_ms: float
    peak_rss_kb: int
    cpu_time: float
    throughput: float
    checksum: int = 0
    error_rate: float = 0.0
    p99_ms: float = 0.0


@dataclass
class Evaluation:
    """候选的评价结果。"""
    candidate_id: str
    correctness_ok: bool
    decision: str              # ACCEPTED / REJECTED / DOMINATED / INVALID / INFEASIBLE
    improvement: dict          # {metric: ratio}
    median: Optional[dict] = None
    violations: Optional[list] = None   # 硬约束违反详情


def obs_to_dict(o: Observation) -> dict:
    return asdict(o)


def eval_to_dict(e: Evaluation) -> dict:
    return asdict(e)
