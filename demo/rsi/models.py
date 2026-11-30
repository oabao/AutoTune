"""核心数据模型与状态机枚举。

本模块只包含纯数据结构与枚举，不包含业务逻辑，
供 rsi 包内其他模块与 web 层共享使用。
"""
from __future__ import annotations

from dataclasses import asdict, dataclass, field
from enum import Enum
from typing import Any, Optional


class TaskStatus(str, Enum):
    """任务状态机：CREATED -> ... -> COMPLETED。"""

    CREATED = "CREATED"
    DISCOVERING = "DISCOVERING"
    BASELINING = "BASELINING"
    ANALYZING = "ANALYZING"
    PLANNING = "PLANNING"
    OPTIMIZING = "OPTIMIZING"
    EXPERIMENTING = "EXPERIMENTING"
    EVALUATING = "EVALUATING"
    ITERATING = "ITERATING"
    COMPLETED = "COMPLETED"


class CandidateStatus(str, Enum):
    """候选配置状态机。"""

    GENERATED = "GENERATED"
    EXPERIMENTING = "EXPERIMENTING"
    EVALUATED = "EVALUATED"
    ACCEPTED = "ACCEPTED"
    REJECTED = "REJECTED"


class Decision(str, Enum):
    """候选评价结论。"""

    PENDING = "PENDING"
    ACCEPTED = "ACCEPTED"
    REJECTED = "REJECTED"
    INVALID = "INVALID"
    INFEASIBLE = "INFEASIBLE"
    DOMINATED = "DOMINATED"


@dataclass
class Parameter:
    """单个参数的运行时视图（含采样值），用于搜索与前端展示。"""

    name: str
    type: str
    value: Any
    default: Any = None
    min: Optional[Any] = None
    max: Optional[Any] = None
    choices: Optional[list] = None
    description: str = ""

    def to_dict(self) -> dict:
        return asdict(self)


@dataclass
class Candidate:
    """一个候选配置，构成以 baseline 为根的演进树节点。"""

    id: str
    parent_id: Optional[str]
    config: dict
    type: str = "PARAMETER"
    status: str = CandidateStatus.GENERATED.value
    hypothesis: str = ""
    created_at: str = ""

    def to_dict(self) -> dict:
        return asdict(self)


@dataclass
class Experiment:
    """一次候选的完整实验：多轮运行 + 中位数代表指标。"""

    id: str
    candidate_id: str
    config: dict
    runs: list = field(default_factory=list)
    metrics: dict = field(default_factory=dict)
    status: str = "PENDING"
    error: str = ""
    started_at: str = ""
    finished_at: str = ""

    def to_dict(self) -> dict:
        return asdict(self)


@dataclass
class Evaluation:
    """评价结果：正确性 -> 约束 -> 性能 -> 统计 -> Pareto。"""

    candidate_id: str
    correctness_ok: bool = False
    correctness_details: list = field(default_factory=list)
    constraint_ok: bool = True
    constraint_details: list = field(default_factory=list)
    performance: dict = field(default_factory=dict)
    confidence: str = "NO_IMPROVEMENT"
    pareto_status: str = "-"
    decision: str = Decision.PENDING.value
    summary: str = ""

    def to_dict(self) -> dict:
        return asdict(self)
