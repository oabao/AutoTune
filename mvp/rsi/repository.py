"""Repository 存储层（对应文档《核心数据模型》3 节）。

提供核心实体的 CRUD 与按外键的查询能力（对应文档索引模式）。
InMemoryRepository 为纯内存实现；JsonFileRepository 在其上加 JSON 文件持久化
（MVP 阶段替代文档中的 PostgreSQL 持久化）。
"""
import dataclasses
import json
import os

from .domain import (
    Organization, Project, Program, ProgramVersion,
    Workload, CorrectnessContract, OptimizationGoal, OptimizationTask,
)


class InMemoryRepository:
    def __init__(self):
        self.organizations = {}
        self.projects = {}
        self.programs = {}
        self.program_versions = {}
        self.workloads = {}
        self.contracts = {}
        self.goals = {}
        self.tasks = {}

    def _changed(self):
        """数据变更钩子，子类可重写以持久化。"""
        pass

    # ---- Organization ----
    def add_organization(self, o: Organization):
        self.organizations[o.id] = o
        self._changed()

    def get_organization(self, oid: str):
        return self.organizations.get(oid)

    # ---- Project ----
    def add_project(self, p: Project):
        self.projects[p.id] = p
        self._changed()

    def get_project(self, pid: str):
        return self.projects.get(pid)

    def list_projects(self, organization_id: str = None):
        if organization_id:
            return [p for p in self.projects.values()
                    if p.organization_id == organization_id]
        return list(self.projects.values())

    # ---- Program ----
    def add_program(self, p: Program):
        self.programs[p.id] = p
        self._changed()

    def get_program(self, pid: str):
        return self.programs.get(pid)

    def list_programs(self, project_id: str = None):
        if project_id:
            return [p for p in self.programs.values() if p.project_id == project_id]
        return list(self.programs.values())

    # ---- ProgramVersion ----
    def add_program_version(self, v: ProgramVersion):
        self.program_versions[v.id] = v
        self._changed()

    def get_program_version(self, vid: str):
        return self.program_versions.get(vid)

    def list_program_versions(self, program_id: str):
        return [v for v in self.program_versions.values()
                if v.program_id == program_id]

    # ---- Workload ----
    def add_workload(self, w: Workload):
        self.workloads[w.id] = w
        self._changed()

    def get_workload(self, wid: str):
        return self.workloads.get(wid)

    def list_workloads(self, program_id: str):
        return [w for w in self.workloads.values() if w.program_id == program_id]

    # ---- CorrectnessContract ----
    def add_contract(self, c: CorrectnessContract):
        self.contracts[c.id] = c
        self._changed()

    def get_contract(self, cid: str):
        return self.contracts.get(cid)

    def list_contracts(self, program_id: str):
        return [c for c in self.contracts.values() if c.program_id == program_id]

    # ---- OptimizationGoal ----
    def add_goal(self, g: OptimizationGoal):
        self.goals[g.id] = g
        self._changed()

    def get_goal(self, gid: str):
        return self.goals.get(gid)

    def list_goals(self, program_id: str):
        return [g for g in self.goals.values() if g.program_id == program_id]

    # ---- OptimizationTask ----
    def add_task(self, t: OptimizationTask):
        self.tasks[t.id] = t
        self._changed()

    def get_task(self, tid: str):
        return self.tasks.get(tid)

    def list_tasks_by_program(self, program_id: str):
        return [t for t in self.tasks.values() if t.program_id == program_id]

    def list_tasks_by_project(self, project_id: str):
        return [t for t in self.tasks.values() if t.project_id == project_id]


_ENTITY_TYPES = {
    "organizations": Organization,
    "projects": Project,
    "programs": Program,
    "program_versions": ProgramVersion,
    "workloads": Workload,
    "contracts": CorrectnessContract,
    "goals": OptimizationGoal,
    "tasks": OptimizationTask,
}


class JsonFileRepository(InMemoryRepository):
    """JSON 文件持久化版 Repository（重启不丢失）。"""

    def __init__(self, path: str):
        super().__init__()
        self.path = path
        self._load()

    def _changed(self):
        self._save()

    def _save(self):
        data = {name: {k: dataclasses.asdict(v) for k, v in getattr(self, name).items()}
                for name in _ENTITY_TYPES}
        tmp = self.path + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(data, f, ensure_ascii=False, indent=2)
        os.replace(tmp, self.path)

    def _load(self):
        if not os.path.exists(self.path):
            return
        with open(self.path, encoding="utf-8") as f:
            data = json.load(f)
        for name, cls in _ENTITY_TYPES.items():
            setattr(self, name, {k: cls(**v) for k, v in data.get(name, {}).items()})
