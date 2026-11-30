"""领域实体模型（对应文档《核心数据模型》2~5 节）。

控制平面的核心实体：Organization / Project / Program / ProgramVersion /
Workload / CorrectnessContract / OptimizationGoal / OptimizationTask。
统一使用带前缀的全局唯一 ID（文档 2.2 节），关键关系字段保持结构化。
"""
import uuid
from dataclasses import dataclass, field
from datetime import datetime, timezone


def _now() -> str:
    return datetime.now(timezone.utc).isoformat()


def _new_id(prefix: str) -> str:
    return f"{prefix}{uuid.uuid4().hex[:16]}"


def _empty_dict():
    return {}


@dataclass
class Organization:
    name: str
    description: str = ""
    id: str = field(default_factory=lambda: _new_id("org_"))
    status: str = "ACTIVE"
    created_at: str = field(default_factory=_now)
    updated_at: str = field(default_factory=_now)
    version: int = 1


@dataclass
class Project:
    organization_id: str
    name: str
    description: str = ""
    id: str = field(default_factory=lambda: _new_id("prj_"))
    owner_id: str = None
    status: str = "ACTIVE"
    settings: dict = field(default_factory=_empty_dict)
    created_at: str = field(default_factory=_now)
    updated_at: str = field(default_factory=_now)
    version: int = 1


@dataclass
class Program:
    organization_id: str
    project_id: str
    name: str
    program_type: str
    source_type: str
    description: str = ""
    id: str = field(default_factory=lambda: _new_id("prg_"))
    source_config: dict = field(default_factory=_empty_dict)
    adapter_manifest: dict = field(default_factory=_empty_dict)
    status: str = "DISCOVERING"
    created_at: str = field(default_factory=_now)
    updated_at: str = field(default_factory=_now)
    version: int = 1


@dataclass
class ProgramVersion:
    program_id: str
    id: str = field(default_factory=lambda: _new_id("pvr_"))
    version_name: str = None
    source_revision: str = None
    source_hash: str = None
    build_config: dict = field(default_factory=_empty_dict)
    runtime_config: dict = field(default_factory=_empty_dict)
    environment_fingerprint: dict = field(default_factory=_empty_dict)
    adapter_version: str = None
    created_at: str = field(default_factory=_now)


@dataclass
class Workload:
    program_id: str
    name: str
    workload_type: str
    workload_config: dict
    id: str = field(default_factory=lambda: _new_id("wl_"))
    dataset_hash: str = None
    reproducible: bool = False
    created_at: str = field(default_factory=_now)


@dataclass
class CorrectnessContract:
    program_id: str
    name: str
    contract_version: str
    contract_schema: dict
    id: str = field(default_factory=lambda: _new_id("cc_"))
    mandatory: bool = True
    created_at: str = field(default_factory=_now)


@dataclass
class OptimizationGoal:
    program_id: str
    goal_name: str
    objective_schema: dict
    constraint_schema: dict
    optimization_scope: dict
    search_budget: dict
    id: str = field(default_factory=lambda: _new_id("goal_"))
    approval_policy: dict = field(default_factory=_empty_dict)
    created_at: str = field(default_factory=_now)


@dataclass
class OptimizationTask:
    organization_id: str
    project_id: str
    program_id: str
    program_version_id: str
    goal_id: str
    workload_id: str
    correctness_contract_id: str
    task_name: str
    execution_mode: str = "EXPERIMENT"
    id: str = field(default_factory=lambda: _new_id("task_"))
    status: str = "CREATED"
    strategy_version_id: str = None
    search_budget: dict = field(default_factory=_empty_dict)
    budget_consumed: dict = field(default_factory=_empty_dict)
    started_at: str = None
    completed_at: str = None
    created_at: str = field(default_factory=_now)
    updated_at: str = field(default_factory=_now)
    version: int = 1
