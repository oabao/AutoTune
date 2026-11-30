"""Service 业务层（对应文档《ControlPlane》4 节用户旅程）。

编排控制平面的核心业务：创建组织/项目 → 接入程序（含版本）→ 配置测试集 →
定义正确性契约 → 定义优化目标 → 创建优化任务（含完备性校验）。
"""
from .domain import (
    Organization, Project, Program, ProgramVersion, Workload,
    CorrectnessContract, OptimizationGoal, OptimizationTask,
)


class ControlPlaneService:
    def __init__(self, repository):
        self.repo = repository

    def create_organization(self, name: str, description: str = "") -> Organization:
        org = Organization(name=name, description=description)
        self.repo.add_organization(org)
        return org

    def create_project(self, organization_id: str, name: str,
                       description: str = "") -> Project:
        prj = Project(organization_id=organization_id, name=name,
                      description=description)
        self.repo.add_project(prj)
        return prj

    def add_program(self, organization_id: str, project_id: str, name: str,
                    program_type: str, source_type: str,
                    source_config: dict = None) -> tuple:
        """接入程序，并自动创建初始版本（文档 3.5：任务必须绑定版本）。"""
        prg = Program(organization_id=organization_id, project_id=project_id,
                      name=name, program_type=program_type,
                      source_type=source_type, source_config=source_config or {})
        self.repo.add_program(prg)
        ver = ProgramVersion(program_id=prg.id, version_name="v1",
                             source_hash=(source_config or {}).get("hash"))
        self.repo.add_program_version(ver)
        return prg, ver

    def add_workload(self, program_id: str, name: str, workload_type: str,
                     workload_config: dict, dataset_hash: str = None,
                     reproducible: bool = False) -> Workload:
        wl = Workload(program_id=program_id, name=name,
                      workload_type=workload_type,
                      workload_config=workload_config,
                      dataset_hash=dataset_hash, reproducible=reproducible)
        self.repo.add_workload(wl)
        return wl

    def add_contract(self, program_id: str, name: str, contract_version: str,
                     contract_schema: dict, mandatory: bool = True) -> CorrectnessContract:
        cc = CorrectnessContract(program_id=program_id, name=name,
                                 contract_version=contract_version,
                                 contract_schema=contract_schema,
                                 mandatory=mandatory)
        self.repo.add_contract(cc)
        return cc

    def add_goal(self, program_id: str, goal_name: str, objective_schema: dict,
                 constraint_schema: dict, search_budget: dict) -> OptimizationGoal:
        goal = OptimizationGoal(program_id=program_id, goal_name=goal_name,
                                objective_schema=objective_schema,
                                constraint_schema=constraint_schema,
                                optimization_scope={"allowed_changes": ["PARAMETER"]},
                                search_budget=search_budget)
        self.repo.add_goal(goal)
        return goal

    def create_task(self, program_id: str, task_name: str,
                    execution_mode: str = "EXPERIMENT",
                    search_budget: dict = None) -> OptimizationTask:
        """创建优化任务，校验程序/版本/目标/测试集/契约完备（文档 14.1 时序）。"""
        prg = self.repo.get_program(program_id)
        if not prg:
            raise ValueError("程序不存在")
        versions = self.repo.list_program_versions(program_id)
        if not versions:
            raise ValueError("程序缺少版本，无法创建任务")
        goals = self.repo.list_goals(program_id)
        if not goals:
            raise ValueError("缺少优化目标，请先定义 Goal")
        workloads = self.repo.list_workloads(program_id)
        if not workloads:
            raise ValueError("缺少测试集（Workload），请先配置")
        contracts = self.repo.list_contracts(program_id)
        if not contracts:
            raise ValueError("缺少正确性契约，请先定义")

        task = OptimizationTask(
            organization_id=prg.organization_id,
            project_id=prg.project_id,
            program_id=program_id,
            program_version_id=versions[0].id,
            goal_id=goals[0].id,
            workload_id=workloads[0].id,
            correctness_contract_id=contracts[0].id,
            task_name=task_name,
            execution_mode=execution_mode,
            search_budget=search_budget or {},
        )
        self.repo.add_task(task)
        return task
