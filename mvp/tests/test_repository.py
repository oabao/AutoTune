"""增量 2：Repository 存储层测试（对应文档《核心数据模型》3 节索引模式）。

验证按外键查询的能力：org→projects、project→programs、program→workloads/contracts/goals/tasks。
"""
import unittest

from rsi.domain import (
    Organization, Project, Program, Workload,
    CorrectnessContract, OptimizationGoal, OptimizationTask,
)
from rsi.repository import InMemoryRepository


class TestRepository(unittest.TestCase):
    def setUp(self):
        self.repo = InMemoryRepository()

    def test_add_and_get_organization(self):
        org = Organization(name="数据平台部")
        self.repo.add_organization(org)
        self.assertEqual(self.repo.get_organization(org.id), org)

    def test_list_projects_by_organization(self):
        org = Organization(name="org")
        p1 = Project(organization_id=org.id, name="P1")
        p2 = Project(organization_id=org.id, name="P2")
        self.repo.add_organization(org)
        self.repo.add_project(p1)
        self.repo.add_project(p2)
        got = self.repo.list_projects(org.id)
        self.assertEqual({p.id for p in got}, {p1.id, p2.id})

    def test_list_programs_by_project(self):
        prj = Project(organization_id="org_x", name="p")
        prg = Program(organization_id="org_x", project_id=prj.id,
                      name="transagg", program_type="batch", source_type="git")
        self.repo.add_project(prj)
        self.repo.add_program(prg)
        self.assertEqual(self.repo.list_programs(prj.id), [prg])

    def test_list_workloads_by_program(self):
        wl = Workload(program_id="prg_x", name="w", workload_type="synthetic",
                      workload_config={}, dataset_hash="sha256:abc")
        self.repo.add_workload(wl)
        self.assertEqual(self.repo.list_workloads("prg_x"), [wl])

    def test_list_tasks_by_program(self):
        task = OptimizationTask(
            organization_id="o", project_id="p", program_id="prg_x",
            program_version_id="v", goal_id="g", workload_id="w",
            correctness_contract_id="c", task_name="t")
        self.repo.add_task(task)
        self.assertEqual(self.repo.list_tasks_by_program("prg_x"), [task])

    def test_get_missing_returns_none(self):
        self.assertIsNone(self.repo.get_organization("not-exist"))
        self.assertIsNone(self.repo.get_program("not-exist"))


if __name__ == "__main__":
    unittest.main()
